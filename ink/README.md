# Nabu Ink & Pilot · 0.7.0-beta.1

Desktop companion for Nabu Desktop Commander. The three modes are pen, screen guidance, and supervised computer use. GUI-Owl 1.5 is a selectable local provider. The Nabu Pilot engine prepares the prompt, validates each proposed action and dispatches locally approved input. No proprietary model weights are included.

## راه‌اندازی

پوشه را کامل از حالت فشرده خارج کن. برای اجرای اول، اینترنت و پایتون ۶۴ بیتی نسخهٔ ۳٫۹ تا ۳٫۱۳ یا uv لازم است. پایتون ۳٫۱۲ پیشنهاد می‌شود. روی مک فایل `Start-Mac.command` و روی ویندوز فایل `Start-Windows.cmd` را باز کن. اگر در مک از ترمینال استفاده می‌کنی، در همین پوشه `python3 start.py` را اجرا کن. نصب در پوشهٔ محلی انجام می‌شود.

- روی «قلم» بزن و با ماوس بکش. راست‌کلیک یا Esc حالت قلم را می‌بندد. با کشیدن نام Nabu Ink جای نوار را تغییر بده.
- برای گفتار روی «بگو» بزن و منتظر پیام «گوش می‌دم» بمان. اگر سیستم درخواست مجوز داد، میکروفون را برای همین برنامه یا ترمینال اجراکننده فعال کن. هر بار حداکثر یک دقیقه گوش می‌دهد. «قطع» یا «میکروفون خاموش» آن را متوقف می‌کند.
- هر بار یک فرمان بگو و کمی مکث کن. همان فرمان را می‌توانی در کادر بنویسی و Enter بزنی.
- «بالا سمت راست ستاره بنفش بکش»، «پایین سمت چپ فلش آبی»، «دایره قرمز»، «دور موس دایره بکش» و «بالا سمت چپ خورشید زرد بکش» را امتحان کن. برای حالت موس، هنگام پایان فرمان نشانگر را روی نقطهٔ هدف نگه دار.
- «قلم روشن»، «قلم خاموش»، «برگرد»، «دوباره» و «پاکسازی» هم کار می‌کنند. پاکسازی کل نقاشی‌ها را حذف می‌کند. شکل‌ها شامل دایره، کادر، فلش، خط، قلب، ستاره، خانه، خورشید، گل، درخت و لبخند هستند.
- رنگ‌های قرمز، آبی، سبز، زرد، بنفش و سفید و اندازه‌های کوچک و بزرگ را می‌توانی با شکل بگویی. فرمان دستی و صوتی روی نمایشگری اعمال می‌شود که نشانگر روی آن است.
- دکمهٔ ابر اختیاری است. کار محلی به ورود یا اشتراک نیاز ندارد. برای فرمان از ChatGPT باید نسخهٔ سازگار سرور و عامل کامپیوتر هم فعال باشند.

## راهنما و کنترل

۱. در «تنظیم مدل» مقدار رم، هسته‌ها، حافظهٔ آزاد و حجم دانلود را ببین. برای بررسی مسیرهای رایج همین حساب، «جست‌وجوی مدل‌های موجود در این کامپیوتر» را بزن. این جست‌وجو به نصب مدل نیاز ندارد و مسیرها را روی دستگاه نشان می‌دهد.

۲. موتور گفتار را از TinyASR یا Whisper انتخاب کن. اگر TinyASR برای دستگاه در دسترس نباشد فقط گزینه‌های سازگار نمایش داده می‌شوند. Vosk برای فرمان‌های محدود نقاشی است. در قسمت «ارائه‌دهندهٔ بینایی» اندازهٔ مناسب GUI-Owl را انتخاب کن. برای مدل آموزش‌دیدهٔ خودت، گزینهٔ مدل اختصاصی به دو فایل معتبر GGUF شامل وزن‌های ادغام‌شده و پروژکتور تصویر سازگار با GUI-Owl نیاز دارد. آداپتور LoRA به‌تنهایی کافی نیست.

۳. «نصب و استفاده» را بزن. برای راهنمایی، حالت «راهنمای صفحه» را انتخاب کن. دستور را تایپ کن یا با «بگو» صحبت کن. مثلاً «دکمهٔ ذخیره را نشان بده». برای پیگیری تغییرها، گزینهٔ ۶۰ ثانیه‌ای را در تنظیمات روشن کن. «توقف» پردازش را لغو می‌کند.

۴. برای کار با برنامه‌ها، گزینهٔ «اجازهٔ کنترل محلی با تأیید هر گام» را روشن و ذخیره کن. حالت «کار با کامپیوتر» را انتخاب کن. متن و محل پیشنهاد را بررسی کن و فقط برای گام درست «اجرای گام» را بزن. «اسکرول پایین» و «تایپ کن سلام» هم فرمان‌های مستقیم‌اند. مجوزهای سیستم‌عامل و تنظیمات عامل نابو همچنان لازم‌اند. برنامه روی نمایشگر اصلی کار می‌کند.

۵. با دو بار Esc یا دکمهٔ توقف، درخواست جاری را لغو کن. میان‌بر Ctrl+Shift+Space در مک و ویندوز نوار را به جلو می‌آورد یا کار جاری را متوقف می‌کند. اجرای گامی که از قبل به سیستم‌عامل تحویل شده قابل بازگرداندن نیست.

## Desktop setup

Use a writable folder with a short path. 64-bit Python 3.12 is recommended. The launchers also support uv. Windows targets x64, macOS targets Apple Silicon and Intel. A source checkout needs Go 1.25+ to build the helper. The beta download already contains helpers. The first run creates a private .venv alongside the scripts, installs the dependencies in requirements.txt and retrieves the model when absent. A bundle with the Persian model already present skips the model download. The launcher is unsigned. Follow your OS trust policy. On Linux use a graphical X11 session with PortAudio, libGL and the Qt xcb dependencies.

```sh
python3 start.py --setup-only
python3 start.py
```

After setup, speech is processed on the device. Audio is held in a bounded memory queue and discarded. The toolbar indicates listening and can stop the session. No audio, transcripts or screenshots are sent to the gateway by Ink. Typed input supports short English instructions as well, for example `draw a blue arrow here`. Input recognition is best effort. Use the on-screen controls if a phrase is misunderstood. There is no background startup, permanent drawing storage or automatic screen access. Closing Ink removes all marks. When pen mode is off the transparent canvas lets input through. Exclusive full-screen apps, separate macOS Spaces, permission prompts and some compositors may prevent overlays.

## Model selection and privacy

The picker estimates capacity from free RAM, CPU threads, Apple unified memory, free NVIDIA memory when available, and disk space. It offers GUI-Owl 1.5 Q4_K_M with matching Q8 projection at 2B, 4B, 8B and 32B subject to the estimate. The 2B pair is about 1.55 GB. Lower tiers or no vision are available when resources are limited. An estimate is not a guarantee of runtime compatibility.

TinyASR Persian uses the optional Python bindings on macOS 14+ Apple Silicon and Linux x64 with Python 3.12 or later. Other supported targets can use faster-whisper tiny/base/small in CPU int8 mode. The optional Whisper fallback activates if TinyASR fails to load. The pen uses Vosk. The installer downloads model files from Hugging Face, llama.cpp from GitHub and dependencies from PyPI. Model and runtime archives use pinned SHA-256 values in catalog.json. Files and settings are local under ~/.nabu-ink-models. Closing the app stops microphone input and cancels pending inference. The microphone has a 60-second session limit. Use only trusted custom GGUF files.

Guide and control modes take primary-display snapshots with the toolbar hidden. An image and instruction are kept in a per-step temporary directory while llama.cpp runs and are removed on normal completion or cancellation. Optional guide follow-up samples the screen about every 850 ms for up to one minute and requests another inference on a substantial change. This is not a continuous video service. Analysis speed depends on the model and device. Results can be wrong. Stay present, avoid sensitive screens and inspect each target. A pixel-change check can miss small changes and does not guarantee the foreground window's identity. The assistant never executes model-proposed shell, program-launch or URL operations.

With an existing local Commander agent, allow_desktop_control must also be enabled in its configuration. Set NABU_INK_AGENT_CONFIG to the selected local profile when using a nondefault one. An installed default agent policy takes precedence over the companion's own switch. The supervised loop is capped at ten steps. Stop cancels further steps. Already dispatched input cannot be recalled. Global shortcuts depend on OS permissions. Use the visible stop button if shortcuts are unavailable.

## Optional ChatGPT integration

The new `draw` operation needs a compatible gateway in public cloud MCP mode and an updated desktop agent. The original hosted deployment can continue to provide its existing tools while local Ink runs separately. No server is contacted by the standalone drawing app.

1. Use the current branch for both gateway and agent. Keep existing OAuth configuration and per-device enrollment. Refresh the MCP tool schema in the client after gateway rollout.
2. In the chosen agent's private JSON file set `"allow_screen_draw": true` and restart the agent. This is independent of navigation, terminal, input, audio and screenshot permissions. Keep the default false on other profiles.
3. In the same OS account start Ink and toggle the cloud icon on. Wait for the next device heartbeat (normally up to 15 seconds). The device must list `draw` in its enabled desktop actions. The icon allows active, opted-in agents in this OS account to deliver marks. Switch it off to revoke the session and remove remote drawings.
4. An authorized client may call `desktop_action` with a selected device ID, `operation` set to `draw`, and `path` set to a literal such as `star yellow 800 200 medium`. Read `request_result` for the completion status. Gateway request history and normal quota rules apply. The tool never activates the mic.
5. Shapes are `circle box arrow line heart star house sun flower tree smile`. Colors are `red blue green yellow purple white`. X and Y are integers from 0 to 1000 from the top left of the primary display, indicating the center or arrow tip. Sizes are `small medium large`. Remote marks disappear after 60 seconds. The literal `clear` removes remote marks only.

The helper polls a session-specific inbox in the user's private ~/.nabu-ink folder only while enabled. No socket server runs. A fresh session nonce prevents delivery to a later session. Keep the agent and gateway clocks synchronized. Jobs older than 20 seconds are rejected. A successful job means the overlay accepted the shape. It does not confirm that the user saw it.

### Model filename search through Commander Cloud

An updated agent can advertise find_model if its private agent JSON includes a nonempty model_search_roots array of absolute directories specifically approved for this purpose. Defaults are empty. Use only model folders, never an entire drive. Restart the agent after an approved change. The gateway and OAuth tool schema must also support this operation.

Call desktop_action with operation find_model and path set to exactly pilot, gui-owl, tinyasr or whisper. Read request_result. The action reads matching filenames in configured roots and returns a root number and relative path. Paths are visible in the account request results. It does not return file contents. The scan skips hidden subdirectories and symlinks, with bounds of 40 results, 60,000 entries and 10 seconds. An empty, partial or inaccessible search is not proof that the machine lacks a model.

## Testing

From this directory run `python -m unittest -v` in the prepared environment. The Qt tests run offscreen and need no microphone. In ../src run `go test -race ./...` and `go vet ./...`. Test the actual microphone, focus, click-through, multiple monitors and OS privacy prompts on each target OS before distributing signed builds.

The Persian speech model is [vosk-model-small-fa-0.42](https://alphacephei.com/vosk/models) from Alpha Cephei, distributed under Apache 2.0. The source checkout downloads the verified model at first setup. A bundled copy includes its license and attribution. Nabu Ink source follows the parent repository MIT license.
