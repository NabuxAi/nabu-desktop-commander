# Training the Pilot model

The Pilot's local model is [GUI-Owl 1.5](https://huggingface.co/mPLUG/GUI-Owl-1.5-2B-Instruct)
(MIT, built on Qwen3-VL). This folder holds what is needed to adapt it with
LoRA on trajectories the Pilot logs itself.

Status: the data pipeline is tested end to end on CPU. **No fine-tuning run
has been done yet** — everything below the "Train" heading is untested until
a GPU job runs.

## 1. Collect trajectories

Every `pilot run --log DIR` writes `steps.jsonl` and `screens/<sha>.png`.
A run becomes training data only if a `meta.json` beside it says
`{"solved": true}` — a run that was not checked to have reached its goal
teaches the model its own mistakes.

For a first dataset there is a generator that needs no human and no model:
it opens a randomized form (size, position, font, button order, list length,
scroll position), asks an oracle that knows the true widget geometry for each
step, executes the steps through the real desktop backend, and keeps the run
only if the form ends in the requested state.

```sh
# Linux with Xvfb, xdotool, ImageMagick and python3-tk
NABU_GEN_DIR=/data/gen NABU_GEN_COUNT=240 NABU_GEN_SEED=1 \
  go test -run TestLinuxFormDataGen -timeout 60m ./src
```

This is synthetic, single-window data. It targets two measured weaknesses of
the 2B model (see the README baseline): it rarely reports that it is done, and
it does not scroll a list to a row. It does not teach anything about real
applications; for that, checked runs from real use are needed.

Runs are generated in the `guiowl-observe` dialect by default
(`NABU_GEN_DIALECT=guiowl` for the stock format): every answer starts with an
observation written from the true state of the form (field contents, checkbox,
country, visible rows and selection, status line), so the model learns to say
what it sees before it acts. Only what is on the screen is described. Several
generators can run side by side with `NABU_GEN_DISPLAY` and `NABU_GEN_PREFIX`.

Known limit: Tk draws Persian text without bidirectional reordering, so typed
Persian names appear in reversed letter order in the screenshots while the
observation gives them correctly.

## 2. Export

```sh
nabu-commander pilot export --in /data/gen --out /data/gen/train.jsonl
```

One example per step. The context is the conversation exactly as the Pilot
sends it at that step (`TestExportMatchesInference` enforces this), and the
last message is the answer to learn. Image paths are relative to the output
file, so the folder can be moved or uploaded as a whole.

## 3. Check the data

```sh
python training/finetune_lora.py --data /data/gen/train.jsonl --dry-run 6
```

Tokenizes with the real processor and prints what the loss would be computed
on. Runs on CPU, no model weights needed.

## 4. Train (needs a GPU, not run yet)

```sh
python training/finetune_lora.py --data /data/gen/train.jsonl --out nabu-pilot-2b-lora
```

- LoRA rank 16 on the attention and MLP projections of the language model
  (196 layers, about 17 M trainable parameters, 0.7 % of the model). Checked
  against the real architecture: nothing in the vision tower is touched.
- Loss only on the last assistant turn.
- 5 % of the runs are held out (whole runs, not single steps) and the
  validation loss is printed before and after.

## Hugging Face Jobs

`job_generate.sh` (CPU) generates shards in parallel, exports them and uploads
one archive to a private dataset repository. `job_train.sh` (GPU) evaluates the
base model twice (stock prompt and observe prompt) with `serve_hf.py`, trains
within a time budget, evaluates the fine-tuned model, converts it to a q8_0
GGUF with llama.cpp and uploads adapter, GGUF, logs and evaluation runs to a
private model repository. Checked before the first GPU run: one CPU training
step with the real model, merge, GGUF conversion, and a llama.cpp answer from
the converted file with the original `mmproj`.

## 5. Use the result

Merge the adapter into the base model (`PeftModel.merge_and_unload()`),
convert the merged language model to GGUF with llama.cpp's
`convert_hf_to_gguf.py` and quantize it. Because the vision tower is frozen,
the image projector file (`mmproj`) of the original GGUF release stays valid.

Then compare before and after with the same evaluation:

```sh
NABU_MODEL_EVAL=1 NABU_MODEL_URL=http://127.0.0.1:8080 NABU_MODEL_DIALECT=guiowl \
  go test -run TestLinuxModelEval -v -timeout 120m ./src
```

The evaluation's own values (Row 25, the country Oman, "hello nabu",
"سلام دنیا") are never produced by the generator.
