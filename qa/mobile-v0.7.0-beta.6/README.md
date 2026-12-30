# Nabu Commander Mobile 0.7.0 beta 6

روی شبیه‌ساز اندروید ۹ پروفایل انتخابی از بتای ۵ باقی ماند. یک خط کشیدیم، با «برگشت» آن را پاک کردیم و خطی در جهت دیگر کشیدیم. فایل PNG را از پوشهٔ Downloads شبیه‌ساز برداشتیم و محتوای آن را بررسی کردیم.

| Upgrade | Quick sketch | First stroke | Undo |
| --- | --- | --- | --- |
| ![Profile retained](android-9-upgrade.png) | ![Blank surface](android-9-sketch.png) | ![Diagonal stroke](android-9-line.png) | ![Blank after Undo](android-9-undo.png) |

| Second stroke | Save in Downloads | Saved PNG |
| --- | --- | --- |
| ![Opposite diagonal](android-9-redraw.png) | ![Android picker](android-9-save.png) | ![Reopened PNG](Nabu-Pilot.png) |

The APK installed on the API 28 emulator and the public download shared SHA-256 `510fd4935500d09d1621147ab78cd4fda45c37bc8cf1830d9a7ca8c734679c2b`. The canvas region matched the original blank surface pixel for pixel after Undo. The exported PNG measured 1289 × 1600 and contained the second diagonal.

[صفحهٔ دانلود موبایل](website-fa.png) · [English download section](website-en.png)

These checks used disposable emulators and local test data. Physical devices, authenticated cloud pairing, native iOS execution and store signing were outside the verified results.

### Renderer loss

[Recovery screen on Android 9](android-9-recovery.png). An Android instrumentation check invoked the installed Pilot WebView client's renderer-loss callback with a simulated crash. It returned true, detached the original WebView and displayed Quick sketch without finishing the activity. This checks the recovery path by simulating the callback. It does not reproduce the Android 15 system failure that affected beta 5. The user must save any drawing they want to keep before leaving the editor.

### Upgrade history

On Android 9 the [profile list](android-9-profiles-beta5.png) and [relaunch](android-9-before-upgrade-beta5.png) show the test profile created in beta 5. The first image above shows it selected in beta 6. The first installation time and package UID were unchanged.

On Android 15 the [fresh launch screenshot](android-15-before-upgrade-beta5.png) shows build **705**. This emulator later recorded a renderer failure in Pilot and a system restart. The package manager subsequently confirmed the upgrade to build **706** with the original first installation time. Installation and launch are separate checks. A successful beta 6 launch on Android 15 has not been established in these results.
