# Nabu Ink & Pilot · 0.7.0-beta.20 (source preview)

The beta 20 preview changes the bundled runtime and needs a full build. The beta 19 downloads below still contain the earlier code. After a local connection starts, Pilot checks for a heartbeat after two seconds and rechecks every 15 seconds. A running agent can be online with fixed system checks disabled. Older gateways may leave this field unknown. The checks cover system, disk and process information only.

If an existing agent is online, Pilot preserves it and explains why the new selections have not been applied. To change sessions, finish pending work, disconnect the first agent on the computer, wait up to 45 seconds for the heartbeat to expire and review the new session in Cloud. Check the actions reported in your workspace. Existing enrollments and permissions stay unchanged.


Desktop companion for Nabu Desktop Commander. The three modes are pen, screen guidance, and supervised computer use. GUI-Owl 1.5 is a selectable local provider. The Nabu Pilot engine prepares the prompt, validates each proposed action and dispatches locally approved input. No proprietary model weights are included.

**Public beta 19 downloads** · [Windows x64](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Windows-0.7.0-beta.19.zip) · [Mac Intel and Apple Silicon](https://github.com/NabuxAi/nabu-desktop-commander/raw/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/Nabu-Pilot-Mac-0.7.0-beta.19.zip) · [Checksums](https://github.com/NabuxAi/nabu-desktop-commander/blob/5d03888458e3cbaa060038ad138815fd13d97ad1ea17532f9e6456a9b1e04f36/downloads/SHA256SUMS)

Verify and extract the entire ZIP. Use `Pilot/Install-Windows.cmd` or `Pilot/Install-Mac.command` with Python 3.12 or uv. These are manual preview builds without publisher signatures or Apple notarization. Sections about `Upgrade-Windows.cmd`, the Runtime folder and the owner-only Windows Access site apply to other bundles.

## Super Full Access · Pilot beta 19

Install a complete beta 19 build for the new agent and panel. An earlier Pilot runtime cannot take these changes as an application patch. Quit the old Pilot after saving your work. If an existing standalone agent is connected, end that session before starting a new one.

1. Open **Cloud → Super Full Access**. Review navigation, drawing, system, disk and process checks, and media if available. Choose the apps, folders and model locations locally. Drawing also needs its active overlay. Windows adds brightness, standby for both displays and requests to list Downloads names. Each Downloads listing requires local approval.
2. Adjust any checkboxes, then **Connect** and review the summary on this device. First-time account linking is separate. Choose the preset again after pairing. Selecting the preset alone starts no session. SSH tasks require a trusted alias and each task has a local prompt. Deployment has its own switch. See [SSH setup](../docs/ssh-tasks.md).
3. In a private Windows build, **Windows access → Super Full Access** selects five groups for the current session. Review fixed drives and text editing, the main display, mouse and keyboard, apps and audio, and dual-monitor standby before choosing **Connect**. Keep the private connection tab open. The preset does not save these selections to preferences. Disconnect or quit Pilot to stop. The normal individual Windows preferences are still available.
4. Use **Restore selection** before connecting to undo a preset. On disconnect the preset ends and session-only permissions clear. Each panel has its own connection and disconnect button. The preset has no shell, administrator, microphone or server-side permission of its own.
5. Check the online device's actions in `device_status`. New agents and gateways include `agent_version`, the running helper's own version, when available. Check **Update report** for the separate Pilot runtime. For checks, look for both `exec_enabled` and `diagnostic`. A previous agent might not report a version.

دکمهٔ **Super Full Access** در صفحهٔ Cloud گزینه‌های موجود همین نشست را انتخاب می‌کند. موارد اضافی را بردار و بعد «اتصال» را بزن. برای ماوس، صفحه‌کلید و فایل‌ها در ویندوز، بخش «دسترسی ویندوز» اتصال جداگانه دارد. برای پایان هر دو نشست از هر دو بخش قطع اتصال کن یا از پایلوت خارج شو. مجوز SSH و انتشار جدا می‌ماند.

### Local private Windows build

From a reviewed source checkout with Go 1.25 and Python 3.12, use `python scripts/package-pilot-base.py --out dist --windows-access-origin https://YOUR-SITE.chatgpt.site` with the lowercase HTTPS origin of your own authenticated, owner-only site. Keep this private build local. The public build omits that origin. The Windows panel reports a missing site explicitly. In Windows Access, **processes** ranks processes by I/O operations per second, then memory. **disks** includes per-volume activity and queue length. Missing performance counters produce empty metrics. Process I/O also includes network and other activity, so the ranking cannot establish which process is using a particular drive.

## Mac installer · beta 19

Quit the previous Pilot after saving your work. Extract the whole ZIP and run `Pilot/Install-Mac.command`. Use 64-bit Python 3.12 or uv and an internet connection for the first setup. Launch the installed app in your user Applications folder. In **Update report** a clean installation shows base and running version `0.7.0-beta.19`. The Chrome extension and its native host are optional. The installer does not turn them on.

For a Mac preview, run `python scripts/package-pilot-base.py --mac --out /tmp/pilot` from a clean checkout with Go 1.25. Both Apple Silicon and Intel helpers are included. Use `--tiny-models DIR` to bundle Persian and VAD from `ink/catalog.json`, Arabic and en-ru-uk from the pinned revision in `ink/tiny_languages.py`, and the PyPI source distribution `tinyasr-0.2.0.tar.gz`. Keep the original filenames. Their hashes are verified before packaging. The combined distribution with these models uses GPL-3.0-or-later. Corresponding sources and license notices are in `tiny-fa/source`. Without the model option, use Whisper or Vosk.

## Automatic application updates

Windows x64 and macOS Intel or Apple Silicon use the installed 0.7.0-beta.19 runtime. The indicator and tray menus expose **App updates**. Automatic installation starts enabled. Turn it off, check manually, skip a staged version or request a rollback in that menu. An automatic restart does not replay a microphone request. A running cloud session, a visible editor, a drawing, a recording or a pending operation postpones the restart.

Pilot checks the official repository about once an hour while open, retrying a failed check after 15 minutes. Each release must be immutable and carry GitHub's SHA-256 digest. The updater checks the exact release URL, archive members, size, syntax and installed runtime fingerprint. Only the listed application modules can change through this channel. User data, the updater, permissions and native binaries stay outside the update archive. The previous version remains available until the new process starts and passes its five-second health check. An interrupted trial is skipped on the next launch.

For a first install, run the **Pilot desktop OTA** workflow manually to build the base preview, or build it locally using `python scripts/package-pilot-base.py --out dist` from the repository root. Extract the entire bundle and use Install-Windows.cmd or Install-Mac.command. A checkout and a pre-OTA installation cannot self-bootstrap. The base archive uses the existing Python installer and requires the platform prerequisites. The base is a build artifact for local review.

For later compatible releases protect `pilot-v0.7.0-beta.*` tags and the release environment, then enable immutable releases on the official repository. Pushing a newer reviewed tag runs the UI and isolated restart tests and publishes an immutable prerelease. No publication runs on a regular main push. If the native helper, frozen modules or dependencies change, produce a new reviewed base and runtime fingerprint. The build script rejects incompatible patches.

در نسخهٔ نصب‌شده، پایلوت هر ساعت نسخهٔ جدید را بررسی می‌کند. هنگام ضبط صدا، نقاشی یا اتصال فعال صبر می‌کند و سپس بدون سؤال دوباره اجرا می‌شود. از منوی «به‌روزرسانی برنامه» می‌توانی نصب خودکار را خاموش کنی یا به نسخهٔ قبلی برگردی.


## Dual monitor standby on Windows

Install this full Windows build. The Python-only updater cannot replace the native agent. In **Windows access**, enable **Both monitors** and connect. This permission is separate from files, input, screenshots and audio. It resets when the session ends. Request `display_off` with the exact connected host using `nabu_access_action`. Use the request ID with `nabu_access_result`. On the Commander cloud route use operation `display_off` with path `both` on an opted-in PC. Both routes require two active Windows targets. A confirmed result has `active_targets=2`, `sent=true` and `session_off=true`. Windows reports one session state. Do not retry if delivery is uncertain. Use the mouse or keyboard to wake the displays.

For a local one-time action, run Nabu-Monitors-Off.exe. This shortcut needs no network or remote access grant.

## Desktop patch 0.7.0-beta.16 for the beta 15 runtime

This patch adds the automatic check setting, UTC time of the last check and result to **Update report**. It does not change permissions, collect extra device data, or restart the app automatically. A successful check alone does not prove installation.

To verify, first start a full installation of 0.7.0-beta.15 on Windows x64 or on a Mac. Wait for App updates to show the staged update. After saving your work, quit Pilot from the tray or menu bar and reopen it. Allow five seconds for startup confirmation. In Update report, verify running 0.7.0-beta.16, status confirmed, no pending update and the asset digest from the published release. A pending package is applied on restart. Earlier installers need a full runtime upgrade first.

## Windows x64 beta 15

Run Upgrade-Windows.cmd from the extracted desktop bundle. Close any older standalone Access window first. Open Windows access in Pilot, choose permissions and select Connect. Keep the authenticated private connection tab open and match its account code on first use. The shared desktop core handles the session. No additional Access application is required.

The four permission groups cover files and Downloads, primary display capture, mouse and keyboard input, and approved apps and audio. A files grant allows listing drives and editing text files. Input can operate the foreground app. Grant only what you need. Saved checkbox choices never start a connection on launch. Stop with Disconnect, Esc or Quit. Revoke also clears local account pairing. If the tab stops responding the desktop session expires. Offline voice controls and cloud connection are independent.

برای اتصال، بخش «دسترسی ویندوز» را در پایلوت باز کنید، مجوزها را انتخاب کنید و «اتصال» را بزنید. تب خصوصی را باز نگه دارید. در اولین اتصال شناسهٔ حساب را بررسی کنید. برای پایان کار «قطع اتصال» را بزنید.

For a private deployment, set the Go link flag `-X main.accessOrigin=https://your-owner-only-site.chatgpt.site` when building the existing Windows core. Use the origin of your own authenticated, owner-only ChatGPT Site. Without the build setting access stays unavailable. This build changes native code and requires the full Windows bundle.

## Windows and Mac beta 13

Right-click the top-center indicator. Choose **Brightness, audio & music** to dim all displays with a software overlay, reset it, mute or unmute system output, adjust volume, or select a local music folder. The dimmer leaves at least 20% visibility and clears on quit. It does not change the monitor's hardware setting. Use **Find and play** to locate audio by filename or artist folder. The default path is the system Music folder. The player supports local MP3, WAV, FLAC, M4A, AAC, OGG and Opus files that the installed decoder can read. A choice appears for multiple matches.

Select **YOLO+ · Quick controls** for a 10-minute local voice session. It covers only these quick controls. Click the indicator to start listening if needed. Stop listening or hide the indicator to revoke the session. Full desktop input remains a separate Windows control. Cloud tools only offer the operations advertised by each device.

روی آیکون کوچک بالای صفحه راست‌کلیک کن. از «نور، صدا و موسیقی» پوشهٔ آهنگ‌ها را انتخاب کن. بگو «نور صفحه رو کم کن»، «صدا ۴۰ درصد»، «میوت کن»، «آهنگ باران رو پخش کن» یا «موزیک رو قطع کن». حالت YOLO+ با تأیید محلی تا ده دقیقه برای همین فرمان‌ها فعال می‌ماند. اگر نام فایل را اشتباه شنید، نام را با «پیدا کن و پخش کن» تایپ کن.

### Beta 12 application patch

Once beta 12 has started from the beta 11 runtime, choose **Update report** from the indicator or tray. Wait for the report to change from **trial** to **confirmed**. Check that the base is 0.7.0-beta.11 and the running version is 0.7.0-beta.12. The local report includes the OS, architecture, package SHA-256, pending version and rollback status. Choose **Copy** to copy it. The app does not upload the report.

برای بررسی نتیجه، روی آیکون نابو راست‌کلیک کن و «گزارش به‌روزرسانی» را باز کن. اگر مقدار running برابر 0.7.0-beta.12 و وضعیت confirmed باشد، برنامه با نسخهٔ تازه اجرا شده است. گزارش فقط با زدن «کپی» در کلیپ‌بورد ذخیره می‌شود.


### Follow a drawing across commands

In Draw, say or type “Draw a star on the left”, “Draw a star on the right”, “Draw a circle”, “Fill the last star yellow”, then “Draw an arrow to it”. The arrow points to the last edited star even though the circle is newer. You can also select the first, second or third shape, name a side or connect a circle to a star. References use the marks in this local drawing session. Clearing them also clears their context. A crowded or overlapping pair can leave too little room for a connector.

Choose the paint bucket to fill by clicking. The menu beside it offers solid or gradient paint, outline, removal and three opacity levels. The plus button opens more colors. Right-click to release the mouse. Undo restores previous fills and arrows. Open **Art** to draw an alpine sunset, a butterfly garden or a space scene. These are layered vector drawings. Change a part by clicking it or asking, for example, “Make the wings purple”. PNG export saves only the local drawing on the last edited screen, with transparency. Desktop pixels and remote marks stay out of the image.

در حالت Draw بگو «آخرین ستاره رو رنگ کن» و بعد «حالا فلش بکش به سمتش». مثال‌های دیگر «ستارهٔ اول رو آبی کن»، «از دایره به ستاره فلش بکش»، «یه منظره بکش»، «سقف خونه رو قرمز کن» و «بال پروانه رو بنفش کن». اگر میکروفون کلمه‌ای را اشتباه شنید، فرمان را در نوار بنویس. انتخاب سطل رنگ و کلیک روی بخشی از طرح هم همان قسمت را رنگ می‌کند.

### Local Windows checks

Right-click the indicator and open **Windows checks · PowerShell** for a local run. You can preview the exact check and save its output as text. To use a compatible Windows stdio client, choose **Copy Windows checks MCP config**, merge the copied server entry into the client's local configuration and reconnect. Copy it again after changing install folders. This server is separate from cloud drawing and has no network listener. A cloud ChatGPT connection does not automatically gain this tool.

The tool **windows_check** accepts a single **check** name. Available names are **powershell_version**, **windows_version**, **local_time**, **system_disk_free_gib** and **os_64_bit**. Each maps to a fixed, read-only PowerShell expression. No command text, script path, destination, file contents or extra arguments are accepted. The returned value is checked against the expected format.

Click **Run** to see the output locally. **Save** writes a text file to a location you choose. **Share result** returns the displayed value to the calling MCP client, which may pass it to a cloud model. Cancel or close to withhold it. Before running PowerShell version, local time or the 64-bit check you can opt in to automatically run and return that same result type up to ten more times in ten minutes. Each repeat includes a four-second cancel window. Cancel or disconnect the local server to end repeat access. No approval survives a server restart.

Desktop input stays in Pilot's supervised control mode. For a specific point use “click at 25% 70%” or «کلیک کن روی ۲۵٪ ۷۰٪» on the primary monitor. The first percentage is measured from the left, the second from the top. Review the proposed step before execution. For text use “type Hello” or «تایپ کن سلام».

### Speech and setup

**Speak** keeps listening until you stop or hide the app. Press the microphone button or Esc to stop. Desktop tasks can pause audio while Pilot works. The Windows session ends at screen lock. Keep the microphone visible, and remember that anyone nearby can issue commands. **24/7** in the Windows menu adds a wake phrase. The choice of speech language is separate from the menu language.

Use **ASR** on the drawing toolbar or right-click the small indicator and select **TinyASR languages**. Choose one speech language or regional variant at a time. A check mark indicates local files. Selecting a language stops the microphone. Click Speak after selecting. **Download all** caches 38 models for 94 language, dialect and writing-system options. It does not enable simultaneous recognition. The drawing toolbar displays the last recognized phrase when the input has no unsent edit. Drawing and computer commands use a smaller set of translated phrases. An unsupported voice command does not start screen capture in ordinary compact mode. Explicit desktop tasks still require screen consent. Reset it from the indicator menu.

TinyASR-enabled Apple Silicon packages contain the Persian, English/Russian/Ukrainian and Arabic models. On Mac, install with Python 3.12 or 3.13 on macOS 14+ Apple Silicon to enable the TinyASR picker. Intel Mac uses Whisper. Additional models download over HTTPS only after you choose them. Sizes and SHA-256 hashes are in tiny-packs.json. The cache is under ~/.nabu-ink-models/tiny-languages.

**Chrome 0.9.1** is optional. Enable the local Chrome bridge in Windows setup or in Chrome bridge settings on Mac. Load the extracted Chrome folder as an unpacked extension, then choose All tabs → Allow web tabs. Choose Connect all tabs separately to enable multi-window Pilot commands and local MCP access. See Chrome/README.md for site permissions and review steps.

در نوار نقاشی، ASR را بزن، زبان را انتخاب کن و بعد Speak را بزن. برای فعال ماندن میکروفون نیازی به گفتن «نابو» نیست مگر اینکه حالت 24/7 را فعال کرده باشی. فرمان «یک آدم فضایی سبز بکش» را هم امتحان کن. زبان گفتار را جداگانه انتخاب کن. گزینهٔ دانلود همه، مدل‌ها را روی دستگاه نگه می‌دارد و نیازی به اجرای هم‌زمان آن‌ها ندارد.

۱. از منوی کنار ساعت، نسخهٔ قبلی را با Quit ببند. کل فایل را از حالت فشرده خارج کن و Upgrade-Windows.cmd را اجرا کن. در بخش زبان گفتار، فارسی را انتخاب کن. زبان منو مستقل است.

۲. روی نشان بالای صفحه راست‌کلیک کن. برای فرمان صوتی پیوسته گزینهٔ 24/7 را روشن کن. بعد از بوق بگو «نابو، یک دایره قرمز بکش». صداهای دیگر هم می‌توانند فرمان بدهند. با Esc متوقف کن.

۳. در Full، فرمان‌های عادی ماوس و صفحه‌کلید می‌توانند بدون تأیید هر مرحله اجرا شوند. برای تشخیص صفحه ابتدا در تنظیم مدل، GUI-Owl را نصب کن. برای کارهای حساس Full را خاموش کن.

۴. برای استفاده از MCP محلی، MCP drawing را روشن کن. Copy local MCP config را بزن و تنظیمات را در کلاینت محلی وارد کن. ارتباط ابری به پشتیبانی draw در سرویس و عامل ویندوز و مجوز جداگانه نیاز دارد.

### Voice and desktop sessions

- Setup offers Persian TinyASR independently of the UI language. The Windows x64 package includes the native engine, Persian weights, Silero VAD and the Vosk Persian command model. The first setup still needs internet access for Python packages and optional Whisper. A failed recognition can produce a wrong command. Try “نابو، یک دایره قرمز بکش” in continuous mode. Try “یه قلب قرمز بکش” instead of a single syllable.
- Right-click the indicator. **24/7 · Say Nabu** listens locally in the visible session with a green dot. Say Nabu or نابو before each voice command. A wake phrase does not identify a speaker. Anyone nearby could trigger an action. The microphone pauses for desktop work. After successful completion it can resume. Press Esc or click the listening indicator to stop. Locking the Windows desktop, hiding Pilot or closing it ends the session. Use **Start with Windows** for a visible per-user startup shortcut. It does not restore Full or 24/7 after a restart. Disable it before uninstalling. **Listen when opened** is separate.
- **YOLO · Move & scroll** enables pointer navigation for up to ten minutes with an amber dot. **Full · Desktop control** adds clicks, dragging, typing and navigation keys to the current session with a red dot. Full allows up to 40 steps per task. The user must enable local control. Review any change to an enrolled profile. Use **Local desktop permission** to revoke it. For arbitrary visual tasks install a compatible model from Model settings. The offline drawing engine and simple commands do not require GUI-Owl.
- Full asks for review for certain key combinations and when labels, tasks or window titles suggest sensitive actions. These checks can miss risks. Keep it away from sensitive windows and untrusted content. Press Esc to stop pending actions. An already dispatched input cannot be recalled. Full never grants a cloud client shell, input or microphone access.
- **MCP drawing** enables an overlay session with a blue dot. Use **Copy local MCP config** with a local stdio client. The bundled helper implements the ink-mcp subcommand and one tool, draw. Example arguments are {"shape":"star","color":"yellow","fill":"orange","x":800,"y":200,"size":"medium"}. Use {"shape":"clear"} to clear remote marks only. The client receives success after an overlay acknowledgement. Cloud drawing separately needs a compatible agent, gateway and connector schema, and **Cloud drawing permission** in the device profile. Check that device_status lists draw before issuing a cloud request.

### Building the native recognizer

Source and licenses ship under tiny-fa/source. The upstream revision is [39021c5](https://github.com/dkaraush/tinyasr/tree/39021c5372df3d311c9968583c60331e03ab097b). The combined Pilot package with TinyASR is distributed under GPL-3.0-or-later. Retain the individual MIT, Apache-2.0 and font notices. For the Windows x64 runtime use Rust 1.101.0 with the Windows GNU standard library and MinGW-w64. In the source folder run the following command.

```sh
rustc --edition=2024 --crate-name tinyasr --crate-type cdylib --cfg 'feature="std"' --cfg 'feature="c-api"' -C opt-level=3 -C panic=abort src/lib.rs --target x86_64-pc-windows-gnu -C linker=x86_64-w64-mingw32-gcc-posix -C link-arg=-static-libgcc -o ../tinyasr.dll
```

Place fa.tzf.gz and silero_vad.onnx.gz from the pinned URLs in catalog.json next to the DLL. Check both model hashes. When rebuilding, verify your local DLL and update DLL_SHA in tiny_windows.py to match the trusted build. Recreate the package manifest for a new version. The Go helper and launcher source is included in CommanderSource in the Windows ZIP. To build from there use Go with GOOS=windows and GOARCH=amd64.

```sh
go build -trimpath -ldflags "-s -w -X main.version=0.7.0-beta.11" -o nabu-windows-amd64.exe .
go build -trimpath -ldflags "-s -w" -o NabuChrome.exe ./cmd/chrome-pilot
go build -trimpath -ldflags "-s -w -H=windowsgui" -o NabuPilot.exe ./cmd/pilot-launcher
```

## Open Pilot through Nabu Commander Cloud

Extract the entire Windows x64 archive and close any older Pilot instance. Run `Upgrade-Windows.cmd` once as your ordinary Windows user. Keep the Pilot and Runtime folders beside the command. The bundled uv tool can obtain Python 3.12 if needed. Internet access is required for setup. This preview is unsigned. Follow your Windows trust policy.

Setup offers to add only the installed NabuPilot.exe under the name `Nabu Pilot` on an existing, verified Nabu profile with desktop navigation enabled. No terminal, file, input or remote audio permissions are added. If several profiles are present, select the matching device. The program refuses conflicting aliases, edited configurations, and profiles using a different gateway. It does not register a new agent or change sign-in behavior.

The existing Commander agent reads its application list at startup. For a matching standard per-user Task Scheduler installation, a local confirmation offers to restart the running task. In other cases, close and reopen the existing Nabu Desktop Commander agent once. Wait for the next heartbeat and check for `open_app` and the exact name `Nabu Pilot` on the selected device. An accepted request confirms the handoff only. It does not confirm microphone readiness.

The separate setup prompt can start one visible 60-second voice session. Later cloud launches only reveal Pilot. Click the indicator locally to listen. Use the installed indicator’s right-click menu → Cloud launch settings to review or remove this grant. Restart the existing agent after a change. Remove the grant before uninstalling.

در ویندوز نسخهٔ قبلی پایلوت را ببند و کل فایل فشرده را استخراج کن. فایل Upgrade-Windows.cmd را اجرا کن. اجازهٔ باز شدن برنامه و شروع شنیدن دو انتخاب جدا هستند. اگر درخواست راه‌اندازی دوبارهٔ عامل را ندیدی، برنامهٔ قبلی Nabu Desktop Commander را یک بار ببند و باز کن. برای برداشتن مجوز روی نشان نصب‌شده راست‌کلیک کن و «تنظیمات اجرای ابری» را بزن.

## Windows beta 5 · microphone ready sound

Extract the whole Windows ZIP. Quit an older Pilot instance first. Run Listen-Windows.cmd for one visible microphone session until stopped. This option does not change the startup preference. First setup needs a network connection and 64-bit Python 3.12 or uv. For a Start menu shortcut run Install-Windows.cmd. The regular launcher respects your existing microphone setting.

The 180 ms cue sounds once after the speech model loads and the microphone supplies a valid audio block. Wait for it to finish before speaking. While the cue plays, incoming audio is excluded from recognition. The right-click menu has a Microphone ready sound switch. The sound uses the Windows output volume. Check the moving waveform if your output is muted.

در ویندوز ابتدا نسخهٔ قبلی را از کنار ساعت ببند. پوشه را کامل استخراج کن و برای یک نوبت شنیدن فایل Listen-Windows.cmd را باز کن. پس از صدای کوتاه صحبت کن. از منوی راست‌کلیک می‌توانی «صدای آماده شدن میکروفون» را خاموش کنی.

## Compact voice control on Mac and Windows

The 76 × 32 indicator appears at the top center of the display under the pointer. It stays clear of the system menu bar. Click to start or stop a voice session. Right-click to switch languages, type a command, open the panel, or enable **Listen when opened**. The microphone starts off by default. Windows also offers a wake phrase.

English is the initial language. The menu and speech selector also offer Persian, Arabic, Spanish, French, German, Turkish, Portuguese, Russian, Hindi, simplified Chinese, Japanese, Korean and Italian. Some advanced dialogs use English outside Persian. A language change ends the current listening session and is saved for the next launch. Persian and Arabic use right-to-left layout with a bundled Vazirmatn Arabic-script font under the SIL Open Font License in Vazirmatn-OFL.txt. Latin text uses system fallback fonts.

The waveform reflects input volume. Moving dots indicate preparation or transcription, a spinner indicates an action, and amber bars mean approval is pending. A green dot marks an open microphone when the waveform is hidden. Right-click for error details. Use “Draw a red circle” or “Open calculator” for a first test. Screen controls require local permission and default to per-action review. Clicking the indicator never approves an action.

## نشان فرمان صوتی

در مک و ویندوز نشان کوچک بالای صفحه و وسط نمایشگر قرار می‌گیرد. برای فارسی روی نشان راست‌کلیک کن و از منوی Language گزینهٔ «فارسی» را انتخاب کن. با یک کلیک شنیدن شروع می‌شود و کلیک بعدی آن را متوقف می‌کند. برای اجرای خودکار هنگام باز کردن برنامه گزینهٔ «با باز کردن برنامه گوش بده» را فعال کن. میان‌بر Ctrl + Shift + Space شنیدن را فعال می‌کند. دسترسی میکروفون را سیستم‌عامل کنترل می‌کند.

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

TinyASR Persian uses the optional Python bindings on macOS 14+ Apple Silicon and Linux x64 with Python 3.12 or later. Other supported targets can use faster-whisper tiny/base/small in CPU int8 mode. The optional Whisper fallback activates if TinyASR fails to load. The Windows Persian option uses the bundled native TinyASR engine with a second Vosk recognition pass for short commands. The installer downloads model files from Hugging Face, llama.cpp from GitHub and dependencies from PyPI. Model and runtime archives use pinned SHA-256 values in catalog.json. Files and settings are local under ~/.nabu-ink-models. Closing the app stops microphone input and cancels pending inference. To stop listening, click the microphone again. Use only trusted custom GGUF files.

Guide and control modes take primary-display snapshots with the toolbar hidden. An image and instruction are kept in a per-step temporary directory while llama.cpp runs and are removed on normal completion or cancellation. Optional guide follow-up samples the screen about every 850 ms for up to one minute and requests another inference on a substantial change. This is not a continuous video service. Analysis speed depends on the model and device. Results can be wrong. Stay present, avoid sensitive screens and inspect each target. A pixel-change check can miss small changes and does not guarantee the foreground window's identity. The assistant never executes model-proposed shell, program-launch or URL operations.

With an existing local Commander agent, allow_desktop_control must also be enabled in its configuration. Set NABU_INK_AGENT_CONFIG to the selected local profile when using a nondefault one. An installed default agent policy takes precedence over the companion's own switch. The supervised loop is capped at ten steps. Stop cancels further steps. Already dispatched input cannot be recalled. Global shortcuts depend on OS permissions. Use the visible stop button if shortcuts are unavailable.

## Optional ChatGPT integration

The new `draw` operation needs a compatible gateway in public cloud MCP mode and an updated desktop agent. The original hosted deployment can continue to provide its existing tools while local Ink runs separately. Local drawing does not require cloud access. Only explicit cloud actions check pairing or start a connection.

1. Use the current branch for both gateway and agent. Keep existing OAuth configuration and per-device enrollment. Refresh the MCP tool schema in the client after gateway rollout.
2. In the chosen agent's private JSON file set `"allow_screen_draw": true` and restart the agent. This is independent of navigation, terminal, input, audio and screenshot permissions. Keep the default false on other profiles.
3. In the same OS account start Ink and toggle the cloud icon on. Wait for the next device heartbeat (normally up to 15 seconds). The device must list `draw` in its enabled desktop actions. The icon allows active, opted-in agents in this OS account to deliver marks. Switch it off to revoke the session and remove remote drawings.
4. An authorized client may call `desktop_action` with a selected device ID, `operation` set to `draw`, and `path` set to a literal such as `star yellow 800 200 medium`. Read `request_result` for the completion status. Gateway request history and normal quota rules apply. The tool never activates the mic.
5. Shapes are `circle box arrow line heart star house sun flower tree smile alien`. Colors are `red blue green yellow purple white`. X and Y are integers from 0 to 1000 from the top left of the primary display, indicating the center or arrow tip. Sizes are `small medium large`. Remote marks disappear after 60 seconds. The literal `clear` removes remote marks only.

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
