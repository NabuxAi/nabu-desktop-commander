# Nabu Ink & Pilot · 0.7.0-beta.17

Desktop companion for Nabu Desktop Commander. The three modes are pen, screen guidance, and supervised computer use. GUI-Owl 1.5 is a selectable local provider. The Nabu Pilot engine prepares the prompt, validates each proposed action and dispatches locally approved input. No proprietary model weights are included.

## Automatic application updates

Windows x64 and macOS Intel or Apple Silicon use the installed 0.7.0-beta.17 runtime. The indicator and tray menus expose **App updates**. Automatic installation starts enabled. Turn it off, check manually, skip a staged version or request a rollback in that menu. An automatic restart does not replay a microphone request. A running cloud session, a visible editor, a drawing, a recording or a pending operation postpones the restart.

Pilot checks the official repository about once an hour while open, retrying a failed check after 15 minutes. Each release must be immutable and carry GitHub's SHA-256 digest. The updater checks the exact release URL, archive members, size, syntax and installed runtime fingerprint. Only the listed application modules can change through this channel. User data, the updater, permissions and native binaries stay outside the update archive. The previous version remains available until the new process starts and passes its five-second health check. An interrupted trial is skipped on the next launch.

For a first install, run the **Pilot desktop OTA** workflow manually to build the base preview, or build it locally using `python scripts/package-pilot-base.py --out dist` from the repository root. Extract the entire bundle and use Install-Windows.cmd or Install-Mac.command. A checkout and a pre-OTA installation cannot self-bootstrap. The base archive uses the existing Python installer and requires the platform prerequisites. The base is a build artifact for local review.

For later compatible releases protect `pilot-v0.7.0-beta.*` tags and the release environment, then enable immutable releases on the official repository. Pushing a newer reviewed tag runs the UI and isolated restart tests and publishes an immutable prerelease. No publication runs on a regular main push. If the native helper, frozen modules or dependencies change, produce a new reviewed base and runtime fingerprint. The build script rejects incompatible patches.

در نسخهٔ نصب‌شده، پایلوت هر ساعت نسخهٔ جدید را بررسی می‌کند. هنگام ضبط صدا، نقاشی یا اتصال فعال صبر می‌کند و سپس بدون سؤال دوباره اجرا می‌شود. از منوی «به‌روزرسانی برنامه» می‌توانی نصب خودکار را خاموش کنی یا به نسخهٔ قبلی برگردی.

## Windows beta 6 · open Pilot through Nabu Commander Cloud

Extract the entire Windows x64 archive and close any older Pilot instance. Run `Upgrade-Windows.cmd` once as your ordinary Windows user. Keep the Pilot and Runtime folders beside the command. The bundled uv tool can obtain Python 3.12 if needed. Internet access is required for setup. This preview is unsigned. Follow your Windows trust policy.

Setup offers to add only the installed NabuPilot.exe under the name `Nabu Pilot` on an existing, verified Nabu profile with desktop navigation enabled. No terminal, file, input or remote audio permissions are added. If several profiles are present, select the matching device. The program refuses conflicting aliases, edited configurations, and profiles using a different gateway. It does not register a new agent or change sign-in behavior.

The existing Commander agent reads its application list at startup. For a matching standard per-user Task Scheduler installation, a local confirmation offers to restart the running task. In other cases, close and reopen the existing Nabu Desktop Commander agent once. Wait for the next heartbeat and check for `open_app` and the exact name `Nabu Pilot` on the selected device. An accepted request confirms the handoff only. It does not confirm microphone readiness.

The separate setup prompt can start one visible 60-second voice session. Later cloud launches only reveal Pilot. Click the indicator locally to listen. Use the installed indicator’s right-click menu → Cloud launch settings to review or remove this grant. Restart the existing agent after a change. Remove the grant before uninstalling.

در ویندوز نسخهٔ قبلی پایلوت را ببند و کل فایل فشرده را استخراج کن. فایل Upgrade-Windows.cmd را اجرا کن. اجازهٔ باز شدن برنامه و شروع شنیدن دو انتخاب جدا هستند. اگر درخواست راه‌اندازی دوبارهٔ عامل را ندیدی، برنامهٔ قبلی Nabu Desktop Commander را یک بار ببند و باز کن. برای برداشتن مجوز روی نشان نصب‌شده راست‌کلیک کن و «تنظیمات اجرای ابری» را بزن.

## Windows beta 5 · microphone ready sound

Extract the whole Windows ZIP. Quit an older Pilot instance first. Run Listen-Windows.cmd for one visible microphone session of up to 60 seconds. This option does not change the startup preference. First setup needs a network connection and 64-bit Python 3.12 or uv. For a Start menu shortcut run Install-Windows.cmd. The regular launcher respects your existing microphone setting.

The 180 ms cue sounds once after the speech model loads and the microphone supplies a valid audio block. Wait for it to finish before speaking. While the cue plays, incoming audio is excluded from recognition. The right-click menu has a Microphone ready sound switch. The sound uses the Windows output volume. Check the moving waveform if your output is muted.

در ویندوز ابتدا نسخهٔ قبلی را از کنار ساعت ببند. پوشه را کامل استخراج کن و برای یک نوبت شنیدن فایل Listen-Windows.cmd را باز کن. پس از صدای کوتاه صحبت کن. از منوی راست‌کلیک می‌توانی «صدای آماده شدن میکروفون» را خاموش کنی.

## Compact voice control on Mac and Windows

The 76 × 32 indicator appears at the top center of the display under the pointer. It stays clear of the system menu bar. Click to start or stop a voice session. Right-click to switch languages, type a command, open the panel, or enable **Listen when opened**. The microphone starts off by default. Each session lasts up to 60 seconds.

English is the initial language. The menu and speech selector also offer Persian, Arabic, Spanish, French, German, Turkish, Portuguese, Russian, Hindi, simplified Chinese, Japanese, Korean and Italian. Some advanced dialogs use English outside Persian. A language change ends the current listening session and is saved for the next launch. Persian and Arabic use right-to-left layout with a bundled Vazirmatn Arabic-script font under the SIL Open Font License in Vazirmatn-OFL.txt. Latin text uses system fallback fonts.

The waveform reflects input volume. Moving dots indicate preparation or transcription, a spinner indicates an action, and amber bars mean approval is pending. A green dot marks an open microphone when the waveform is hidden. Right-click for error details. Use “Draw a red circle” or “Open calculator” for a first test. A screen-control action requires local permission and confirmation. Clicking the indicator never approves an action.

## نشان فرمان صوتی

در مک و ویندوز نشان کوچک بالای صفحه و وسط نمایشگر قرار می‌گیرد. برای فارسی روی نشان راست‌کلیک کن و از منوی Language گزینهٔ «فارسی» را انتخاب کن. با یک کلیک شنیدن شروع می‌شود و کلیک بعدی آن را متوقف می‌کند. برای اجرای خودکار هنگام باز کردن برنامه گزینهٔ «با باز کردن برنامه گوش بده» را فعال کن. میان‌بر Ctrl + Shift + Space تا ۶۰ ثانیه شنیدن را فعال می‌کند. دسترسی میکروفون را سیستم‌عامل کنترل می‌کند.

- هنگام گوش دادن، موج صدا دیده می‌شود. سه نقطهٔ متحرک یعنی فرمان در حال پردازش است. برای جزئیات خطا یا باز کردن پنل، روی نشان راست‌کلیک کن.
- فرمان‌های «دایره قرمز»، «بالا سمت راست ستاره بکش»، «برگرد» و «گوش نده» با مدل فارسی کار می‌کنند. برای جمله‌های آزاد مثل «تایپ کن سلام» از بخش تنظیم مدل، TinyASR یا Whisper را راه‌اندازی کن.
- «ماشین حساب رو باز کن» و «سایت نابو باز کن» فرمان‌های ثابت هستند. سایر برنامه‌ها را ابتدا در بخش اتصال به نابو انتخاب کن.
- برای تشخیص عناصر صفحه، مدل GUI-Owl یا مدل سازگار لازم است. برای تغییر روی کامپیوتر، کنترل محلی را فعال و پیشنهاد هر گام را بررسی کن. کلیک روی نشان، فرمان منتظر تأیید را لغو می‌کند.

## لینوکس

روی دسکتاپ X11 با پردازندهٔ x86-64، پایتون ۳٫۱۲ و pip و venv، کتابخانه‌های Qt و xcb و PortAudio را آماده کن. در پوشهٔ استخراج‌شده `sh Install-Linux.sh` را اجرا کن. این فرمان یک نسخهٔ مخصوص کاربر را در `~/.local/share/NabuPilot/0.7.0-beta.3` می‌سازد. سپس از منوی برنامه‌ها Nabu Pilot را باز کن. برای اجرای مستقیم از سورس، `sh Start-Linux.sh` را بزن. روی لینوکس به‌جای میان‌بر سراسری از دکمه‌های پنل استفاده کن. پشتیبانی از رسم روی دسکتاپ Wayland تأیید نشده است. برای کنترل پنجره‌ها ممکن است xdotool لازم باشد. راه‌اندازی اول اینترنت لازم دارد.

## نصب و پنل

- برای نصب از بستهٔ بتا، همهٔ فایل‌ها را استخراج کن و از پوشهٔ استخراج‌شده در ویندوز x64 فایل `Install-Windows.cmd` و در مک Apple Silicon یا Intel فایل `Install-Mac.command` را اجرا کن. پایتون ۳٫۱۲ نسخهٔ ۶۴ بیتی یا uv و اینترنت برای راه‌اندازی اول لازم است. برنامه امضای تجاری ندارد. سیاست امنیتی سیستم را رعایت کن.
- روی مک میان‌بر برنامه در Applications حساب خودت و روی ویندوز در منوی Start قرار می‌گیرد. فایل‌های برنامه داخل پوشهٔ NabuPilot کاربر با شماره نسخه نصب می‌شوند. اطلاعات ورود عامل قبلی تغییری نمی‌کند. نصب، برنامه را برای ورود بعدی به سیستم به‌صورت خودکار فعال نمی‌کند.
- بعد از اجرا، پنل از آیکون ستاره در نوار منوی مک یا ناحیهٔ اعلان ویندوز در دسترس است. بستن پنل با × میکروفون، نقاشی از ابر و پیشنهادهای در انتظار را متوقف می‌کند. برای بازگشت روی آیکون بزن. اگر ناحیهٔ اعلان در دسترس نباشد، پنجره کوچک می‌شود. «خروج کامل» اتصال خود پنل را هم می‌بندد.
- در «میز کار» حالت را انتخاب کن و «شروع» را بزن. «فرمان صوتی» از حالت انتخابی استفاده می‌کند. «جست‌وجوی مدل» فهرست محلی را باز می‌کند. برای مدل‌های بینایی و گفتار به «تنظیم مدل» برو.
- در «اتصال به نابو» دکمهٔ «بررسی اتصال» فقط وضعیت را می‌خواند. اگر عامل دیگری آنلاین باشد، پنل جای آن را نمی‌گیرد. برای شروع اتصال جدید با مجوزهای انتخابی پنل باید ابتدا عامل قبلی را روی همان دستگاه متوقف کنی و منتظر آفلاین شدنش بمانی. دسترسی به برنامه‌ها و پوشه‌ها فقط برای همین اتصال باقی می‌ماند.

## اجرای مستقیم بدون نصب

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

Use a writable folder with a short path. 64-bit Python 3.12 is recommended. The launchers also support uv. Windows targets x64, macOS targets Apple Silicon and Intel. A source checkout needs Go 1.25+ to build the helper. The beta download already contains helpers. On macOS and Windows, first setup downloads Whisper Tiny and the small Persian Vosk model (about 130 MiB total, separate from Python dependencies) if missing. The first run creates a private .venv alongside the scripts, installs the dependencies in requirements.txt and retrieves the model when absent. A bundle with the Persian model already present skips the model download. The launcher is unsigned. Follow your OS trust policy. On Linux use a graphical X11 session with PortAudio, libGL and the Qt xcb dependencies.

```sh
python3 start.py --setup-only
python3 start.py
```

After setup, speech is processed on the device. Audio is held in a bounded memory queue and discarded. The toolbar indicates listening and can stop the session. No audio, transcripts or screenshots are sent to the gateway by Ink. Typed input supports short English instructions as well, for example `draw a blue arrow here`. Input recognition is best effort. Use the on-screen controls if a phrase is misunderstood. There is no background startup, permanent drawing storage or automatic screen access. Exiting Ink removes all marks. Closing the toolbar hides local marks until the next drawing session. When pen mode is off the transparent canvas lets input through. Exclusive full-screen apps, separate macOS Spaces, permission prompts and some compositors may prevent overlays.

## Model selection and privacy

The picker estimates capacity from free RAM, CPU threads, Apple unified memory, free NVIDIA memory when available, and disk space. It offers GUI-Owl 1.5 Q4_K_M with matching Q8 projection at 2B, 4B, 8B and 32B subject to the estimate. The 2B pair is about 1.55 GB. Lower tiers or no vision are available when resources are limited. An estimate is not a guarantee of runtime compatibility.

TinyASR Persian uses the optional Python bindings on macOS 14+ Apple Silicon and Linux x64 with Python 3.12 or later. Other supported targets can use faster-whisper tiny/base/small in CPU int8 mode. The optional Whisper fallback activates if TinyASR fails to load. The Persian pen defaults to Vosk. The installer downloads model files from Hugging Face, llama.cpp from GitHub and dependencies from PyPI. Model and runtime archives use pinned SHA-256 values in catalog.json. Files and settings are local under ~/.nabu-ink-models. Closing the app stops microphone input and cancels pending inference. The microphone has a 60-second session limit. Use only trusted custom GGUF files.

Guide and control modes take primary-display snapshots with the toolbar hidden. An image and instruction are kept in a per-step temporary directory while llama.cpp runs and are removed on normal completion or cancellation. Optional guide follow-up samples the screen about every 850 ms for up to one minute and requests another inference on a substantial change. This is not a continuous video service. Analysis speed depends on the model and device. Results can be wrong. Stay present, avoid sensitive screens and inspect each target. A pixel-change check can miss small changes and does not guarantee the foreground window's identity. The assistant never executes model-proposed shell, program-launch or URL operations.

With an existing local Commander agent, allow_desktop_control must also be enabled in its configuration. Set NABU_INK_AGENT_CONFIG to the selected local profile when using a nondefault one. An installed default agent policy takes precedence over the companion's own switch. The supervised loop is capped at ten steps. Stop cancels further steps. Already dispatched input cannot be recalled. Global shortcuts depend on OS permissions. Use the visible stop button if shortcuts are unavailable.

## Optional ChatGPT integration

The new `draw` operation needs a compatible gateway in public cloud MCP mode and an updated desktop agent. The original hosted deployment can continue to provide its existing tools while local Ink runs separately. Local drawing does not require cloud access. Only explicit cloud actions check pairing or start a connection.

1. Use the current branch for both gateway and agent. Keep existing OAuth configuration and per-device enrollment. Refresh the MCP tool schema in the client after gateway rollout.
2. In the chosen agent's private JSON file set `"allow_screen_draw": true` and restart the agent. This is independent of navigation, terminal, input, audio and screenshot permissions. Keep the default false on other profiles.
3. In the same OS account start Ink and toggle the cloud icon on. Wait for the next device heartbeat (normally up to 15 seconds). The device must list `draw` in its enabled desktop actions. The icon allows active, opted-in agents in this OS account to deliver marks. Switch it off to revoke the session and remove remote drawings.
4. An authorized client may call `desktop_action` with a selected device ID, `operation` set to `draw`, and `path` set to a literal such as `star yellow 800 200 medium`. Read `request_result` for the completion status. Gateway request history and normal quota rules apply. The tool never activates the mic.
5. Shapes are `circle box arrow line heart star house sun flower tree smile`. Colors are `red blue green yellow purple white`. X and Y are integers from 0 to 1000 from the top left of the primary display, indicating the center or arrow tip. Sizes are `small medium large`. Remote marks disappear after 60 seconds. The literal `clear` removes remote marks only.

The helper polls a session-specific inbox in the user's private ~/.nabu-ink folder only while enabled. No socket server runs. A fresh session nonce prevents delivery to a later session. Keep the agent and gateway clocks synchronized. Jobs older than 20 seconds are rejected. A successful job means the overlay accepted the shape. It does not confirm that the user saw it.

### Model filename search through Commander Cloud

An updated agent can advertise find_model if its private agent JSON includes a nonempty model_search_roots array of absolute directories specifically approved for this purpose. Defaults are empty. Use only model folders, never an entire drive. Restart the agent after an approved change. The gateway and OAuth tool schema must also support this operation.

Call desktop_action with operation find_model and path set to exactly pilot, gui-owl, tinyasr or whisper. Read request_result. The action reads matching filenames in configured roots and returns a root number and relative path. Paths are visible in the account request results. It does not return file contents. The scan skips hidden subdirectories and symlinks, with bounds of 40 results, 60,000 entries and 10 seconds. An empty, partial or inaccessible search is not proof that the machine lacks a model.

## Resident panel and pairing

The panel opens an existing enrollment only after a local request. The Windows lookup covers both roaming AppData and the per-user installer in LocalAppData. macOS uses Application Support. Only the Nabu HTTPS origin is accepted for account checks. For a missing enrollment, confirm the browser pairing through the bundled verify action. Then start a session from the Cloud page. A confirmed start uses the restricted agent --panel mode. Session grants stay in memory. The separate Windows Cloud launch settings can update the one approved application after local confirmation. End the session from the cloud page or fully quit the panel. Other installed agents run independently.

Its in-memory grants are limited to navigation and selected local application names, an optional Finder/Explorer folder, chosen model folders and an optional drawing session. The panel process owns the permission pipe. Closing it cancels polling. These grants do not enable command execution, file transfer, desktop input, microphone or screenshots. The gateway tool schema still determines what a connected client can request. Selecting a navigation folder alone never enables reading or writing its files. Existing full agents may use desktop_folder_root separately from file_root.

The install launchers use the distributed bundle.json inventory. For a source checkout use the Start launchers instead. A local bundle hash detects incomplete or damaged copies and is not a signature. To remove this beta, use full exit, then remove its versioned shortcut and the matching versioned NabuPilot directory from the user's local application data. Model caches and Commander enrollment are separate.

## Testing

From this directory run `python -m unittest -v` in the prepared environment. The Qt tests run offscreen and need no microphone. In ../src run `go test -race ./...` and `go vet ./...`. Test the actual microphone, focus, click-through, multiple monitors and OS privacy prompts on each target OS before distributing signed builds.

The Persian speech model is [vosk-model-small-fa-0.42](https://alphacephei.com/vosk/models) from Alpha Cephei, distributed under Apache 2.0. The source checkout downloads the verified model at first setup. A bundled copy includes its license and attribution. Nabu Ink source follows the parent repository MIT license.
