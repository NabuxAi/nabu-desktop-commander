# Quiz reels with NabuMotion

One typed command renders 15-second quiz videos on your own computer with [NabuMotion](https://motion.nabuxai.com). It is off by default. It does not turn on terminal execution: a request names a project folder and a video number, and everything else comes from the local configuration.

## Set up a computer

NabuMotion must be on the computer, with its dependencies and its Chrome Headless Shell installed, and ffmpeg on the PATH (or its path in `NABUMOTION_FFMPEG`). Put these in the device's private `agent.json` and restart the agent.

```json
{
  "allow_quiz_reel": true,
  "quiz_reel_root": "/Users/me/Quizzes",
  "nabumotion_dir": "/Users/me/NabuMotion/app",
  "nabumotion_node": "/usr/local/bin/node"
}
```

`nabumotion_node` is Node 22.18 or later, or the NabuMotion app's own program, which can stand in for Node. All three paths are absolute. The device offers the command only while all of them exist.

Each folder in `quiz_reel_root` is one series: `quiz.json` and, each optional, `BG`, `MUSIC`, `SFX` and `FONTS`. NabuMotion's `src/quiz-reel/README.md` describes them.

## Render

On the computer itself, without a gateway or an account:

```sh
nabu-commander quiz-reel --config agent.json --project space --preview
nabu-commander quiz-reel --config agent.json --project space --video 1
```

From an agent, through the local MCP adapter (`nabu-commander mcp --enable-jobs`, or `--yolo --device ID`), use `render_quiz_reel` with `device_id`, `project` and either `preview: true` or `video: 1` to `50`. Queue one job per video, then read each report with `get_job`. The gateway and the agent both need this version. A workspace account cannot queue this command; it needs the administrator token.

Previews go to `<project>/OUTPUT/_preview`, with `preview_sheet.png` to approve a series at a glance. Videos go to `<project>/OUTPUT/quiz_01.mp4` and so on, and replace an earlier render of the same number.

## Limits

- The project is one folder name. Paths, `..` and links that lead out of the projects folder are refused, and so is a link in place of `quiz.json` or `OUTPUT`. This is not an operating system sandbox: media files are read with the user's own rights.
- NabuMotion gets a short list of environment variables. Tokens and `NODE_OPTIONS` are not passed on.
- A render may take up to 15 minutes. The agent does nothing else meanwhile, and a running render cannot be cancelled from the gateway.
- Exit code 2 means that the files were made but something needs a look, such as a text that is too long. The report names it under `problems`.
