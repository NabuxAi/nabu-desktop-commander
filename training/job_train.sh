#!/bin/sh
# Hugging Face Job (GPU): evaluate the base model, fine-tune it with LoRA on
# the generated runs, evaluate again, convert the result to GGUF and upload
# everything to a private model repository.
#
#   NABU_SHA          repository commit to use
#   NABU_DATASET      dataset repo id holding nabu-pilot-forms.tar
#   NABU_MODEL_REPO   model repo id for the results, e.g. mrchatgpt/nabu-pilot-2b
#   NABU_BUDGET       training minutes (default 55)
#   NABU_LLAMA_SHA    llama.cpp commit for the GGUF conversion
#   HF_TOKEN          secret
set -eu
curl -fsSL "https://raw.githubusercontent.com/NabuxAi/nabu-desktop-commander/$NABU_SHA/training/job_setup.sh" -o /tmp/setup.sh
. /tmp/setup.sh
cd /work/repo/training
mkdir -p /out
python -m pip install -q torch torchvision "transformers==5.27.1" "peft==0.22.0" accelerate pillow huggingface_hub numpy sentencepiece
python -c "import torch; print('torch', torch.__version__, 'cuda', torch.cuda.is_available(), torch.cuda.get_device_name(0))"

python - <<'PY'
import os, tarfile
from huggingface_hub import hf_hub_download
p = hf_hub_download(os.environ["NABU_DATASET"], "nabu-pilot-forms.tar", repo_type="dataset")
tarfile.open(p).extractall("/data")
PY
echo "examples: $(wc -l < /data/gen/train.jsonl)"

evaluate() { # name dialect [adapter]
  python serve_hf.py --port 8097 ${3:+--adapter "$3"} > "/out/serve-$1.log" 2>&1 &
  server=$!
  until curl -sf http://127.0.0.1:8097/health > /dev/null; do
    kill -0 "$server" || { cat "/out/serve-$1.log"; exit 1; }
    sleep 3
  done
  NABU_MODEL_EVAL=1 NABU_MODEL_URL=http://127.0.0.1:8097 NABU_MODEL_DIALECT="$2" NABU_EVAL_DIR="/out/eval-$1" \
    /work/pilot.test -test.run TestLinuxModelEval -test.v -test.timeout 60m > "/out/eval-$1.log" 2>&1 || true
  kill "$server"
  wait "$server" 2>/dev/null || true
  sed -n '/RESULT:/,$p' "/out/eval-$1.log"
}

evaluate base-guiowl guiowl
evaluate base-observe guiowl-observe

python finetune_lora.py --data /data/gen/train.jsonl --out /out/adapter --time-budget "${NABU_BUDGET:-55}" --merge-out /work/merged 2>&1 | tee /out/train.log

evaluate tuned-observe guiowl-observe /out/adapter

git init -q /work/llama.cpp
git -C /work/llama.cpp fetch -q --depth 1 https://github.com/ggml-org/llama.cpp "$NABU_LLAMA_SHA"
git -C /work/llama.cpp checkout -q FETCH_HEAD
python -m pip install -q /work/llama.cpp/gguf-py
python /work/llama.cpp/convert_hf_to_gguf.py /work/merged --outtype q8_0 --outfile /out/nabu-pilot-2b-q8_0.gguf 2>&1 | tail -n 5
ls -la /out

python - <<'PY'
import os
from huggingface_hub import HfApi
api = HfApi()
repo = os.environ["NABU_MODEL_REPO"]
api.upload_folder(folder_path="/out", repo_id=repo, repo_type="model", commit_message="LoRA run at " + os.environ["NABU_SHA"][:12])
print("uploaded to", repo)
PY
