#!/bin/sh
# Hugging Face Job (CPU): generate checked form runs in parallel shards,
# export them and upload one archive to a private dataset repository.
#
#   NABU_SHA        repository commit to use
#   NABU_DATASET    dataset repo id, e.g. mrchatgpt/nabu-pilot-forms
#   NABU_SHARDS     parallel generators (default 8)
#   NABU_PER_SHARD  runs per generator (default 100)
#   HF_TOKEN        secret, for the upload
set -eu
curl -fsSL "https://raw.githubusercontent.com/NabuxAi/nabu-desktop-commander/$NABU_SHA/training/job_setup.sh" -o /tmp/setup.sh
. /tmp/setup.sh
shards=${NABU_SHARDS:-8}
per=${NABU_PER_SHARD:-100}
mkdir -p /data/gen
i=0
while [ "$i" -lt "$shards" ]; do
  NABU_GEN_DIR=/data/gen/s$i NABU_GEN_COUNT=$per NABU_GEN_SEED=$((1000 + i)) NABU_GEN_DISPLAY=$((40 + 2 * i)) NABU_GEN_PREFIX=s${i}_ \
    /work/pilot.test -test.run TestLinuxFormDataGen -test.v -test.timeout 120m > /data/gen/s$i.log 2>&1 &
  i=$((i + 1))
done
wait
i=0
: > /data/gen/train.jsonl
while [ "$i" -lt "$shards" ]; do
  tail -n 3 /data/gen/s$i.log
  /work/nc pilot export --in /data/gen/s$i --out /data/gen/s$i.jsonl
  cat /data/gen/s$i.jsonl >> /data/gen/train.jsonl
  i=$((i + 1))
done
echo "examples: $(wc -l < /data/gen/train.jsonl)"
tar -C /data -cf /data/nabu-pilot-forms.tar gen
ls -la /data/nabu-pilot-forms.tar
python -m pip install -q huggingface_hub
python - <<'PY'
import os
from huggingface_hub import HfApi
api = HfApi()
repo = os.environ["NABU_DATASET"]
api.upload_file(path_or_fileobj="/data/nabu-pilot-forms.tar", path_in_repo="nabu-pilot-forms.tar", repo_id=repo, repo_type="dataset",
                commit_message="Checked synthetic form runs at " + os.environ["NABU_SHA"][:12])
print("uploaded to", repo)
PY
