# Nabu Ink

An optional desktop companion for Nabu Desktop Commander. Draw above other windows with a pen, a typed command, or a short Persian voice command. This preview draws simple shapes and freehand strokes. It does not read the contents of the desktop, infer object locations from screenshots, or run system commands from speech.

## راه‌اندازی

پوشه را کامل از حالت فشرده خارج کن. برای اجرای اول، اینترنت و پایتون ۶۴ بیتی نسخهٔ ۳٫۹ تا ۳٫۱۳ یا uv لازم است. پایتون ۳٫۱۲ پیشنهاد می‌شود. روی مک فایل `Start-Mac.command` و روی ویندوز فایل `Start-Windows.cmd` را باز کن. اگر در مک از ترمینال استفاده می‌کنی، در همین پوشه `python3 start.py` را اجرا کن. نصب در پوشهٔ محلی انجام می‌شود.

- روی «قلم» بزن و با ماوس بکش. راست‌کلیک یا Esc حالت قلم را می‌بندد. با کشیدن نام Nabu Ink جای نوار را تغییر بده.
- برای گفتار روی «بگو» بزن و منتظر پیام «گوش می‌دم» بمان. اگر سیستم درخواست مجوز داد، میکروفون را برای همین برنامه یا ترمینال اجراکننده فعال کن. هر بار حداکثر یک دقیقه گوش می‌دهد. «قطع» یا «میکروفون خاموش» آن را متوقف می‌کند.
- هر بار یک فرمان بگو و کمی مکث کن. همان فرمان را می‌توانی در کادر بنویسی و Enter بزنی.
- «بالا سمت راست ستاره بنفش بکش»، «پایین سمت چپ فلش آبی»، «دایره قرمز»، «دور موس دایره بکش» و «بالا سمت چپ خورشید زرد بکش» را امتحان کن. برای حالت موس، هنگام پایان فرمان نشانگر را روی نقطهٔ هدف نگه دار.
- «قلم روشن»، «قلم خاموش»، «برگرد»، «دوباره» و «پاکسازی» هم کار می‌کنند. پاکسازی کل نقاشی‌ها را حذف می‌کند. شکل‌ها شامل دایره، کادر، فلش، خط، قلب، ستاره، خانه، خورشید، گل، درخت و لبخند هستند.
- رنگ‌های قرمز، آبی، سبز، زرد، بنفش و سفید و اندازه‌های کوچک و بزرگ را می‌توانی با شکل بگویی. فرمان دستی و صوتی روی نمایشگری اعمال می‌شود که نشانگر روی آن است.
- دکمهٔ ابر اختیاری است. کار محلی به ورود یا اشتراک نیاز ندارد. برای فرمان از ChatGPT باید نسخهٔ سازگار سرور و عامل کامپیوتر هم فعال باشند.

## Desktop setup

Use a writable folder with a short path. 64-bit Python 3.12 is recommended. The launchers also support uv. Windows targets x64, macOS targets Apple Silicon and Intel. The first run creates a private .venv alongside the scripts, installs the dependencies in requirements.txt and retrieves the model when absent. A bundle with the Persian model already present skips the model download. The launcher is unsigned. Follow your OS trust policy. On Linux use a graphical X11 session with PortAudio, libGL and the Qt xcb dependencies.

```sh
python3 start.py --setup-only
python3 start.py
```

After setup, speech is processed on the device. Audio is held in a bounded memory queue and discarded. The toolbar indicates listening and can stop the session. No audio, transcripts or screenshots are sent to the gateway by Ink. Typed input supports short English instructions as well, for example `draw a blue arrow here`. Input recognition is best effort. Use the on-screen controls if a phrase is misunderstood. There is no background startup, permanent drawing storage or automatic screen access. Closing Ink removes all marks. When pen mode is off the transparent canvas lets input through. Exclusive full-screen apps, separate macOS Spaces, permission prompts and some compositors may prevent overlays.

## Optional ChatGPT integration

The new `draw` operation needs a compatible gateway in public cloud MCP mode and an updated desktop agent. The original hosted deployment can continue to provide its existing tools while local Ink runs separately. No server is contacted by the standalone drawing app.

1. Use the current branch for both gateway and agent. Keep existing OAuth configuration and per-device enrollment. Refresh the MCP tool schema in the client after gateway rollout.
2. In the chosen agent's private JSON file set `"allow_screen_draw": true` and restart the agent. This is independent of navigation, terminal, input, audio and screenshot permissions. Keep the default false on other profiles.
3. In the same OS account start Ink and toggle the cloud icon on. Wait for the next device heartbeat (normally up to 15 seconds). The device must list `draw` in its enabled desktop actions. The icon allows active, opted-in agents in this OS account to deliver marks. Switch it off to revoke the session and remove remote drawings.
4. An authorized client may call `desktop_action` with a selected device ID, `operation` set to `draw`, and `path` set to a literal such as `star yellow 800 200 medium`. Read `request_result` for the completion status. Gateway request history and normal quota rules apply. The tool never activates the mic.
5. Shapes are `circle box arrow line heart star house sun flower tree smile`. Colors are `red blue green yellow purple white`. X and Y are integers from 0 to 1000 from the top left of the primary display, indicating the center or arrow tip. Sizes are `small medium large`. Remote marks disappear after 60 seconds. The literal `clear` removes remote marks only.

The helper polls a session-specific inbox in the user's private ~/.nabu-ink folder only while enabled. No socket server runs. A fresh session nonce prevents delivery to a later session. Keep the agent and gateway clocks synchronized. Jobs older than 20 seconds are rejected. A successful job means the overlay accepted the shape. It does not confirm that the user saw it.

## Testing

From this directory run `python -m unittest -v` in the prepared environment. The Qt tests run offscreen and need no microphone. In ../src run `go test -race ./...` and `go vet ./...`. Test the actual microphone, focus, click-through, multiple monitors and OS privacy prompts on each target OS before distributing signed builds.

The Persian speech model is [vosk-model-small-fa-0.42](https://alphacephei.com/vosk/models) from Alpha Cephei, distributed under Apache 2.0. The source checkout downloads the verified model at first setup. A bundled copy includes its license and attribution. Nabu Ink source follows the parent repository MIT license.
