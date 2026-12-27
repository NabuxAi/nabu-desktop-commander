# Nabu Pilot Tabs

Firefox and Safari development builds. Extract the ZIP first. Use a regular web page and open the Nabu toolbar button. Filter by page name or website. Press Enter with a single result to switch to it. Select matching rows and apply an action. Closing tabs requires confirmation. Actions that the browser declines do not count as successful.

## Firefox

Firefox 142 or later. Open about:debugging#/runtime/this-firefox and choose Load Temporary Add-on. Select manifest.json. This build lasts until Firefox restarts. Persistent installation requires a signed build.

## Safari on Mac

In Safari settings, enable features for web developers. In the Developer pane choose Add Temporary Extension and select the extracted extension folder. Safari may ask you to authenticate. The trial ends when you quit Safari or after 24 hours. This folder is not a signed Mac or iOS app.

## Scope

The extension uses the tabs permission to filter open tabs and switch, mute, pin, reload, duplicate or close ordinary HTTP(S) tabs in normal windows. Capabilities depend on the browser. No page injection or background service. No remote content, telemetry, native voice bridge or microphone. Only the language preference is stored locally.

## راهنما

در فایرفاکس فایل manifest.json را از بخش بارگذاری موقت افزونه انتخاب کن. در سافاری مک پوشهٔ استخراج‌شده را به‌عنوان افزونهٔ موقت اضافه کن. با دکمهٔ فارسی می‌توانی زبان رابط را تغییر بدهی. این نسخه برای مدیریت تب‌های وب است و به میکروفون یا اتصال صوتی پایلوت دسترسی ندارد.
