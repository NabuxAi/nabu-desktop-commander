# Control sessions

A control session lets an AI look at the screen of one of your computers and use its mouse and keyboard for a limited time. This page says how it works. What was tested on which system is in [CAPABILITIES.md](CAPABILITIES.md).

## Four things to know first

1. **An approved session reaches everything you reach.** The AI can use files, commands and settings of the computer like a person at its keyboard. Close what it should not see, and have no passwords or card numbers typed.
2. **The pictures leave the computer.** Screenshots and typed text pass through the gateway to the provider of the AI you connected. With `computer_task` they go to NabuGate and the model provider behind it, unless the computer has a model of its own.
3. **`unattended` asks nobody.** It belongs only on a computer you would leave unlocked for that AI.
4. **What a session leaves behind stays.** An AI at your keyboard can also write a script or change a program, and that goes on after Stop. The bar, Stop and the time limit end the session, not what was done in it. Give sessions to an AI you trust with the computer, and look at the log.

## Switching it on and off

Only at the computer, in a terminal window, by typing a phrase. The website, the gateway and a remote job cannot do it.

```
nabu-commander control status
nabu-commander control ask          each session asks at the computer; the normal choice
nabu-commander control unattended   nobody is asked
nabu-commander control off          also ends a live session
nabu-commander control log --tail 50
```

With `--config PATH` or `--profile ID` the command works on another configuration. Control counts as off, whatever the file says,

- while `allow_exec` is on, or while the configuration or a program that this computer starts lies in a folder that remote file jobs may write: a remote request could then change the switch;
- when the mode in the file was not set with this command.

The command refuses to raise the mode while a session waits or is live for any account of yours on this computer, because an AI types with your keyboard. If the mode is raised during a session all the same, the session ends and control is switched off until you switch it on again. These are guards against accidents and against an AI that was talked into something. They cannot hold against a program that runs under your account and is made to get around them.

## A session from start to end

1. The AI calls `control_session` with the computer and a purpose. The gateway checks the account, the permission of the token and the switch.
2. In mode `ask` a question appears on the computer: the client, the purpose, the minutes. No answer within 60 seconds counts as no. After three questions in ten minutes that were refused, not answered or taken back, the computer asks no more for ten minutes.
3. The bar "AI is controlling this computer" appears with a Stop button and the stop key, normally Ctrl+Alt+Shift+Esc. If another program holds that key, the bar names the one that works. Without a bar or a stop key no session starts.
4. The AI works in small steps. After every step it gets a new screenshot, and coordinates always mean pixels of the last one. If the screen changed its layout, the step is refused.
5. The session ends when somebody presses Stop on the bar, the stop key or Stop in the workspace, when the AI ends it, when the time is over (15 minutes unless asked otherwise, at most 60), when the token is revoked, when control is switched off, when the bar disappears, or when the computer has had no contact with the gateway for about 40 seconds. Held keys and buttons are let go every time.

The gateway can end a session but cannot start, lengthen or approve one. The computer checks every step again by itself.

## The tools

`control_session`: `action` is `start`, `status` or `stop`; `device_id`; for start also `purpose` and `minutes`.

`computer`: `action` is one of

| Action | Arguments |
|---|---|
| `screenshot` | `display` for another screen |
| `click`, `double_click`, `right_click`, `move` | `x`, `y` |
| `drag` | `x`, `y`, `to_x`, `to_y` |
| `scroll` | `x`, `y`, `direction`, `amount` |
| `type` | `text`, in any language |
| `key` | `keys`, for example `ctrl+s` or `enter` |
| `wait` | `ms` |

`computer_task`: `action` `start` with a `goal`, then `status` or `cancel`. The model takes at most 40 steps and never runs a shell command. The answer is `done`, `needs_input`, `step_limit`, `stopped` or `failed`, with a short report.

An answer says that input was sent, not that it had the wanted effect. The AI has to read the new screenshot.

## What is kept

| Where | What |
|---|---|
| Gateway, memory | Screenshots, at most five minutes |
| Gateway, disk | Who asked, purpose or goal, times, kind of each action, positions, shortcuts, length of typed text. The text itself only until the computer has answered. At most 30 days, and the last 200 steps of a computer |
| Computer | `control log`: the same without the typed text, one file per month, twelve months. Every line holds a hash of the one before, so a changed or removed line shows |

An owner who sets `control.task.record` keeps screenshots and typed text of tasks on that computer.

A text that is typed one key at a time is kept as "(character)".

## Who may ask

Every client that is signed in with your Nabu account may ask for a session, and so may a personal token with the permission to control. A sign-in has no permission of its own for that yet: connect only clients that may ask. In mode `ask` you still decide every time.

## Settings in the agent configuration

```json
"control": {
  "mode": "off",
  "max_minutes": 60,
  "stop_hotkey": "",
  "task": { "local_url": "", "local_model": "", "local_dialect": "", "record": false }
}
```

A `mode` written by hand does not count; use the command. `local_url` names a vision model on this computer or in this network, see [PILOT.md](PILOT.md).

## The older plans of the dashboard (macOS)

`allow_pilot` with `POST /v1/pilot/tasks` runs a fixed list of up to 20 steps after a question on the Mac: open a URL, mute, wait, click, type one line. It has no screenshots, belongs to a private gateway with one operator, and is separate from control sessions. Click and type need the helper from `bash macos/build-pilot-input.sh`, its absolute path in `pilot_input_helper`, and the Accessibility permission in System Settings.
