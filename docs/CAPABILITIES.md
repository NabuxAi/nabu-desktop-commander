# What works where

State of the code in this repository on 2026-12-23. "Tested" means that somebody or an automatic test ran exactly that; "built" means the code is there and compiles; "in preparation" means do not count on it.

## Control sessions: screen, mouse, keyboard

| System | State | What was run | What was not |
|---|---|---|---|
| Windows 10 and 11 | works, last test open | On Windows 11: the bar with its Stop button, screenshots with the bar left out of the picture. All rules of a session, from the call of an AI to the input, against a screen that exists only in memory | Real mouse and keyboard input, the question before a session on a real screen, screens scaled other than 100 %, several real screens |
| macOS | in preparation | It compiles. The older `pilot` command was run on macOS 27 with a real screen | A control session |
| Linux | not offered | It compiles, and the rules of a session pass their tests with a screen that exists only in memory | There is no stop key that works everywhere, so no session starts |
| Android | in preparation | The server side: jobs reach a phone only with a live session | There is no phone app that takes part in sessions yet |
| iPhone | in preparation | The runtime from an open source project is in `ios/skydive`, unchanged parts checked by their hashes | Nothing was built or run; it needs a Mac with Xcode, an Apple team and a real iPhone |

Windows limits that stay: windows opened with administrator rights, the lock screen and the permission questions of Windows cannot be controlled. Handle those yourself.

## AI clients

| Client | State |
|---|---|
| Claude Code 2.1 with an access token | Tested on 2026-12-23 against this version and a screen in memory: found the computer, started a session, looked, clicked the right shape, typed English and Persian, pressed a shortcut, stopped |
| The official MCP client library, versions 1.32 and 2.3 | Tested the same day in the same way; without a token every call was refused |
| ChatGPT, Claude (web, desktop, phone), Gemini CLI, Codex, Cursor, VS Code | Not tried against this version. The steps in [connect-your-ai.md](connect-your-ai.md) come from their documentation |

## Security

An independent review of the code on 2026-12-23 found no way from one account to the computers of another, and no way for the server to switch control on. It found ways to stall the server and a way for an AI in a session to switch off the questions for later sessions; these are closed and have tests. The review did not cover the phone apps, the installers, the sign-in service or a real screen.

## The rest

| Feature | State |
|---|---|
| Links, searches, approved apps and folders (`desktop_action`) | In use since version 0.5 |
| Goals handed over as a whole (`computer_task`) | Tested with a stand-in for the vision model. The real NabuGate was not asked yet |
| Workspace page | Tested on 2026-12-23 in Chromium: in English and Persian, dark and light, from 320 to 1280 pixels wide, with a stand-in for the server. Then once from start to end with the real server and the real program of the computer, where only the screen, the approval box and the AI model were stand-ins. Not tried in Safari, Firefox or with a screen reader |
| Voice in the workspace | The page is tested with a stand-in for the microphone. The transcription service was not asked yet |
| Testing sites and Android apps on this computer (`nabu-commander local`) | Tested on Windows 11, see [LOCAL_TESTING.md](LOCAL_TESTING.md) |
| Updates with a signature | The mechanism is tested; no signed release was published with it yet |

When you test something on this page, change its row in the same commit.
