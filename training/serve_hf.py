"""A minimal OpenAI-style chat endpoint for evaluating a Pilot model on a GPU.

It answers POST /v1/chat/completions the way the Pilot calls a local model
server (system prompt, text and data-URL screenshots, earlier answers),
greedily, with the Hugging Face model and an optional LoRA adapter. It exists
so that the base model and the fine-tuned one can be compared by the same
evaluation (TestLinuxModelEval) in the same job, without building llama.cpp.

    python serve_hf.py --base mPLUG/GUI-Owl-1.5-2B-Instruct [--adapter DIR] --port 8097

Single request at a time; for evaluation only, not for serving users.
"""

import argparse
import base64
import io
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


def to_hf(messages):
    """OpenAI chat messages to the processor's chat-template messages."""
    from PIL import Image

    out = []
    for m in messages:
        content = m["content"]
        if isinstance(content, str):
            parts = [{"type": "text", "text": content}]
        else:
            parts = []
            for p in content:
                if p["type"] == "text":
                    parts.append({"type": "text", "text": p["text"]})
                elif p["type"] == "image_url":
                    url = p["image_url"]["url"]
                    if not url.startswith("data:"):
                        raise ValueError("only data URLs are accepted")
                    raw = base64.b64decode(url.split(",", 1)[1])
                    parts.append({"type": "image", "image": Image.open(io.BytesIO(raw)).convert("RGB")})
                else:
                    raise ValueError("unsupported content part " + p["type"])
        out.append({"role": m["role"], "content": parts})
    return out


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--base", default="mPLUG/GUI-Owl-1.5-2B-Instruct")
    ap.add_argument("--adapter", default="")
    ap.add_argument("--port", type=int, default=8097)
    ap.add_argument("--max-new-tokens", type=int, default=300)
    args = ap.parse_args()

    import torch
    from transformers import AutoModelForImageTextToText, AutoProcessor

    processor = AutoProcessor.from_pretrained(args.base)
    device = {"": 0} if torch.cuda.is_available() else {"": "cpu"}
    model = AutoModelForImageTextToText.from_pretrained(args.base, dtype=torch.bfloat16, device_map=device)
    if args.adapter:
        from peft import PeftModel

        model = PeftModel.from_pretrained(model, args.adapter)
        model = model.merge_and_unload()
    model.eval()
    lock = threading.Lock()

    class Handler(BaseHTTPRequestHandler):
        def log_message(self, *a):
            pass

        def do_POST(self):
            if self.path.rstrip("/") != "/v1/chat/completions":
                self.send_error(404)
                return
            try:
                req = json.loads(self.rfile.read(int(self.headers.get("Content-Length", 0))))
                messages = to_hf(req["messages"])
                with lock, torch.no_grad():
                    batch = processor.apply_chat_template(messages, tokenize=True, add_generation_prompt=True, return_dict=True, return_tensors="pt").to(model.device)
                    out = model.generate(**batch, max_new_tokens=min(int(req.get("max_tokens", args.max_new_tokens)), 1024), do_sample=False)
                    text = processor.tokenizer.decode(out[0][batch["input_ids"].shape[1]:], skip_special_tokens=True)
                body = json.dumps({"choices": [{"message": {"role": "assistant", "content": text}}]}).encode()
                self.send_response(200)
            except Exception as e:  # report, keep serving
                body = json.dumps({"error": str(e)}).encode()
                self.send_response(500)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

        def do_GET(self):
            self.send_response(200 if self.path == "/health" else 404)
            self.end_headers()

    print(f"serving {args.base} {args.adapter or ''} on 127.0.0.1:{args.port}", flush=True)
    ThreadingHTTPServer(("127.0.0.1", args.port), Handler).serve_forever()


if __name__ == "__main__":
    main()
