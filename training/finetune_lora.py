# /// script
# requires-python = ">=3.10"
# dependencies = [
#   "torch",
#   "torchvision",
#   "transformers>=4.57.1",
#   "peft",
#   "accelerate",
#   "pillow",
#   "huggingface_hub",
# ]
# ///
"""LoRA fine-tuning of GUI-Owl 1.5 (Qwen3-VL) on Nabu Pilot trajectories.

Input is the JSON lines file written by `nabu-commander pilot export`: one
example per logged step, holding the conversation exactly as the pilot sends
it and, as the last message, the answer to learn. Only that last answer is
trained on; everything before it is context.

Only the language model gets LoRA adapters. The vision tower stays frozen, so
the image projector (mmproj) of the original GGUF can be reused unchanged
after merging.

    python finetune_lora.py --data /data/gen/train.jsonl --out ./nabu-pilot-2b-lora
    python finetune_lora.py --data /data/gen/train.jsonl --dry-run 3   # tokenization check, no model

Status: the data path (--dry-run) has been run on CPU with the real processor.
The training loop has NOT been run yet: it needs a GPU.
"""

import argparse
import json
import math
import os
import random
import sys
import time


def load_examples(path):
    base = os.path.dirname(os.path.abspath(path))
    examples = []
    with open(path, encoding="utf-8") as f:
        for line in f:
            if not line.strip():
                continue
            ex = json.loads(line)
            for message in ex["messages"]:
                for part in message["content"]:
                    if part["type"] == "image":
                        # The exporter writes paths relative to the JSONL file.
                        part["path"] = os.path.join(base, part.pop("image"))
            if ex["messages"][-1]["role"] != "assistant":
                raise ValueError(f"{ex['id']}: last message must be the assistant answer")
            examples.append(ex)
    return examples


def encode(processor, example):
    """Tokenize one example and mask the loss to the final assistant answer."""
    import torch

    messages = example["messages"]
    full = processor.apply_chat_template(messages, tokenize=True, add_generation_prompt=False, return_dict=True, return_tensors="pt")
    prompt = processor.apply_chat_template(messages[:-1], tokenize=True, add_generation_prompt=True, return_dict=True, return_tensors="pt")
    ids, prompt_ids = full["input_ids"][0], prompt["input_ids"][0]
    n = prompt_ids.shape[0]
    if n >= ids.shape[0] or not torch.equal(ids[:n], prompt_ids):
        raise ValueError(f"{example['id']}: the prompt is not a prefix of the full conversation; cannot place the labels")
    labels = ids.clone()
    labels[:n] = -100
    full["labels"] = labels.unsqueeze(0)
    return full, n


def dry_run(processor, examples, count):
    tokenizer = processor.tokenizer
    lengths = []
    for ex in examples[:count]:
        batch, n = encode(processor, ex)
        ids = batch["input_ids"][0]
        target = tokenizer.decode(ids[n:], skip_special_tokens=False)
        images = sum(1 for m in ex["messages"] for p in m["content"] if p["type"] == "image")
        image_tokens = int((ids == processor.image_token_id).sum()) if hasattr(processor, "image_token_id") else -1
        lengths.append(ids.shape[0])
        print(f"{ex['id']}: {ids.shape[0]} tokens, {images} images, {image_tokens} image tokens, {ids.shape[0] - n} trained tokens")
        print("  learns:", repr(target))
        want = ex["messages"][-1]["content"][0]["text"]
        if want not in target:
            raise SystemExit(f"{ex['id']}: the trained span does not contain the answer")
    print(f"ok: {len(lengths)} examples, longest {max(lengths)} tokens")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--data", required=True, help="train.jsonl from `pilot export`")
    ap.add_argument("--base", default="mPLUG/GUI-Owl-1.5-2B-Instruct")
    ap.add_argument("--out", default="nabu-pilot-lora")
    ap.add_argument("--epochs", type=float, default=2.0)
    ap.add_argument("--lr", type=float, default=1e-4)
    ap.add_argument("--rank", type=int, default=16)
    ap.add_argument("--accumulate", type=int, default=8, help="examples per optimizer step")
    ap.add_argument("--max-steps", type=int, default=0, help="stop early, for smoke tests")
    ap.add_argument("--time-budget", type=float, default=0, help="stop training after this many minutes and keep what was learned")
    ap.add_argument("--merge-out", default="", help="also write the base model with the adapter merged in, for GGUF conversion")
    ap.add_argument("--holdout", type=float, default=0.05, help="share of runs kept out to report a validation loss")
    ap.add_argument("--seed", type=int, default=1)
    ap.add_argument("--dry-run", type=int, default=0, help="only tokenize this many examples and print what would be learned")
    ap.add_argument("--push", default="", help="Hub repo id to upload the adapter to (private)")
    ap.add_argument("--cpu-smoke", action="store_true", help="run on the CPU without a GPU; only for checking the loop with --max-steps 1")
    args = ap.parse_args()

    from transformers import AutoProcessor

    random.seed(args.seed)
    examples = load_examples(args.data)
    processor = AutoProcessor.from_pretrained(args.base)
    if args.dry_run:
        dry_run(processor, examples, args.dry_run)
        return

    import torch
    from peft import LoraConfig, get_peft_model
    from transformers import AutoModelForImageTextToText

    torch.manual_seed(args.seed)
    if not torch.cuda.is_available() and not args.cpu_smoke:
        sys.exit("a GPU is required for training; use --dry-run to check the data on CPU")
    device = {"": 0} if torch.cuda.is_available() else {"": "cpu"}

    # Hold out whole runs, not single steps: steps of one run share screenshots.
    runs = sorted({ex["id"].rsplit("-", 1)[0] for ex in examples})
    random.shuffle(runs)
    held = set(runs[: max(1, int(len(runs) * args.holdout))])
    train = [ex for ex in examples if ex["id"].rsplit("-", 1)[0] not in held]
    valid = [ex for ex in examples if ex["id"].rsplit("-", 1)[0] in held]
    print(f"{len(train)} training steps, {len(valid)} validation steps from {len(runs)} runs")

    model = AutoModelForImageTextToText.from_pretrained(args.base, dtype=torch.bfloat16, device_map=device)
    model.gradient_checkpointing_enable(gradient_checkpointing_kwargs={"use_reentrant": False})
    model.enable_input_require_grads()  # the frozen embeddings would otherwise cut the gradient
    lora = LoraConfig(
        r=args.rank,
        lora_alpha=2 * args.rank,
        lora_dropout=0.05,
        # Attention and MLP projections of the language model only. The
        # pattern keeps the vision tower out even where layer names coincide.
        target_modules=r".*language_model.*\.(q_proj|k_proj|v_proj|o_proj|gate_proj|up_proj|down_proj)",
        task_type="CAUSAL_LM",
    )
    model = get_peft_model(model, lora)
    model.print_trainable_parameters()

    def loss_of(ex):
        batch, _ = encode(processor, ex)
        batch = {k: v.to(model.device) for k, v in batch.items()}
        return model(**batch).loss

    def validate():
        model.eval()
        with torch.no_grad():
            losses = [loss_of(ex).item() for ex in valid]
        model.train()
        return sum(losses) / max(1, len(losses))

    params = [p for p in model.parameters() if p.requires_grad]
    optimizer = torch.optim.AdamW(params, lr=args.lr, weight_decay=0.0)
    total = math.ceil(len(train) * args.epochs / args.accumulate)
    if args.max_steps:
        total = min(total, args.max_steps)
    warm = max(1, min(20, total // 20))

    def set_lr(step, elapsed):
        # Cosine decay over whichever ends first, the steps or the time budget,
        # so that a run cut short by its budget still ends at a low rate.
        progress = step / total
        if args.time_budget:
            progress = max(progress, elapsed / (args.time_budget * 60))
        factor = (step + 1) / warm if step < warm else 0.5 * (1 + math.cos(math.pi * min(progress, 1.0)))
        for g in optimizer.param_groups:
            g["lr"] = args.lr * factor
        return args.lr * factor

    print(f"{total} optimizer steps; validation loss before training: {validate():.4f}")

    model.train()
    step, seen, running = 0, 0, 0.0
    started = time.time()
    out_of_time = lambda: args.time_budget and time.time() - started > args.time_budget * 60
    lr = set_lr(0, 0)
    while step < total and not out_of_time():
        random.shuffle(train)
        for ex in train:
            loss = loss_of(ex) / args.accumulate
            loss.backward()
            running += loss.item()
            seen += 1
            if seen % args.accumulate == 0:
                torch.nn.utils.clip_grad_norm_(params, 1.0)
                optimizer.step()
                optimizer.zero_grad(set_to_none=True)
                step += 1
                if step % 10 == 0 or step == total:
                    print(f"step {step}/{total} loss {running:.4f} lr {lr:.2e} {(time.time() - started) / 60:.1f} min", flush=True)
                lr = set_lr(step, time.time() - started)
                running = 0.0
                if step >= total or out_of_time():
                    break
    print(f"trained {step} optimizer steps on {seen} examples in {(time.time() - started) / 60:.1f} minutes")
    print(f"validation loss after training: {validate():.4f}")

    model.save_pretrained(args.out)
    processor.save_pretrained(args.out)
    print("adapter saved to", args.out)
    if args.merge_out:
        merged = model.merge_and_unload()
        merged.save_pretrained(args.merge_out)
        processor.save_pretrained(args.merge_out)
        print("merged model saved to", args.merge_out)
    if args.push:
        from huggingface_hub import HfApi

        api = HfApi()
        api.create_repo(args.push, private=True, exist_ok=True)
        api.upload_folder(folder_path=args.out, repo_id=args.push)
        print("adapter uploaded to", args.push)


if __name__ == "__main__":
    main()
