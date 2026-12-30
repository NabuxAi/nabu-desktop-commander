# انتشار اندروید و آیفون نابو

روی رایانهٔ ناشر، دستور زیر را در پوشهٔ پروژه اجرا کنید. با زدن Enter بدون انتخاب گزینه از برنامه خارج می‌شوید. برای دیدن وضعیت ابزارها و تنظیمات بدون ارسال فایل از `bash Publish-Mobile.command check` استفاده کنید. این بررسی فقط وجود ابزارها و متغیرها را نشان می‌دهد.

```sh
bash Publish-Mobile.command
```

| هدف | فرمان |
| --- | --- |
| بررسی پنج فایل بتای ۶ بدون تغییر ریلیز | `bash Publish-Mobile.command verify-downloads` |
| افزودن فایل‌های جاافتاده به GitHub Assets | `bash Publish-Mobile.command assets` |
| ساخت AAB آزمایشی بدون امضا | `bash Publish-Mobile.command play-check --build 707` |
| ساخت و بررسی امضای AAB رسمی روی رایانهٔ ناشر | `bash Publish-Mobile.command play-build --build 707` |
| ارسال برای اعتبارسنجی گوگل بدون انتشار | `bash Publish-Mobile.command play-validate --build 707` |
| درخواست انتشار در مسیر اصلی گوگل پلی | `bash Publish-Mobile.command play-publish --build 707` |
| ساخت آرشیو امضاشدهٔ آیفون روی مک | `bash Publish-Mobile.command ios-archive --build 707` |
| ارسال آرشیو به App Store Connect | `bash Publish-Mobile.command ios-upload --build 707` |
| ارسال همان بیلد برای بازبینی اپل با انتشار خودکار پس از تأیید | `bash Publish-Mobile.command ios-submit --build 707` |

شمارهٔ ۷۰۷ نمونه است. پیش از بارگذاری، آزاد بودن شماره را در فروشگاه مربوطه بررسی کنید. اگر بیلد پردازش شده، برای ثبت درخواست بازبینی اپل همان شماره را بدهید. فایل‌های کلید، رمزها و اطلاعات حساب را در چت یا مخزن قرار ندهید.

## GitHub release files

Use Python 3.10+ and the [GitHub CLI](https://cli.github.com/). Sign in on the publishing computer with repository write access. Run `gh auth status` locally. The assets command verifies the original [mobile beta 6](https://github.com/NabuxAi/nabu-desktop-commander/releases/tag/mobile-v0.7.0-beta.6) manifest against a pinned SHA-256, verifies the four files, checks the release ID, attaches only missing files and checks their hashes on GitHub. It stops on conflicts. Rerun after a partial transfer. Direct downloads in the release notes remain available.

A 401 from `uploads.github.com` means the upload endpoint rejected that session. The local command works independently of Actions. An organization owner can also [resolve the billing lock](https://github.com/organizations/NabuxAi/settings/billing/overview) using [GitHub's account recovery instructions](https://docs.github.com/en/billing/how-tos/troubleshooting/locked-account), then run [Attach verified mobile beta 6 files](https://github.com/NabuxAi/nabu-desktop-commander/actions/workflows/mobile-assets.yml) on main. This workflow uses its own repository token and has no store credentials.

## Google Play

1. Use JDK 17, set `ANDROID_HOME` to the SDK with Android platform 36 and build tools 35.0.0, and install [bundletool](https://github.com/google/bundletool/releases). Put `bundletool` on PATH or point `NABU_BUNDLETOOL` at its local JAR. The Gradle wrapper is included. The store build targets [API 36](https://support.google.com/googleplay/android-developer/answer/11926878?hl=en).
2. Run `play-check`. The launcher builds in a temporary copy, removes the beta label from the bundled drawing board, runs release lint and validates the package, version, SDK and absence of direct installation permission and provider. It saves the AAB in a private folder under Downloads. This unsigned test file cannot be submitted.
3. Use your secret manager to set `NABU_ANDROID_STORE` to the upload keystore path outside this checkout, `NABU_ANDROID_ALIAS`, `NABU_ANDROID_STORE_PASSWORD` and `NABU_ANDROID_KEY_PASSWORD`. Set `NABU_ANDROID_CERT_SHA256` to the upload certificate fingerprint from [Play Console](https://play.google.com/console/). The app signing fingerprint may differ. The launcher verifies signed contents against the upload certificate and rejects the beta 6 preview certificate. Build the signed AAB with `play-build`.
4. Confirm the app record for `com.nabuxai.commander.android`, listing, testing eligibility, privacy, data safety, accessibility service, screen sharing and foreground service declarations in Play Console. Complete first-time setup there. For manual submission, upload the signed AAB from Downloads in Play Console.
5. For API submission install [fastlane](https://docs.fastlane.tools/actions/upload_to_play_store/) on PATH and set `NABU_PLAY_JSON` to the authorized service account JSON path outside the checkout. Both online commands build and verify a fresh signed bundle. Run `play-validate` before `play-publish`. The latter requests a completed production rollout. Check Play Console for review and actual availability.

## App Store Connect

1. Use a Mac with [Xcode 26 or newer and iOS SDK 26 or newer](https://developer.apple.com/support/upcoming-requirements/requirement-20260428a/). Sign in to the Apple Developer team in Xcode. Set `NABU_APPLE_TEAM_ID` locally or enter it at the prompt. The registered bundle ID defaults to `com.nabuxai.commander.ios`. Set `NABU_IOS_BUNDLE_ID` only for another registered identifier.
2. Test the shared Xcode scheme with `bash ios/Test-iPhone.command`. The test uses a temporary simulator. Check the app record, version 0.7.0, screenshots, privacy answers, export compliance and review details in [App Store Connect](https://appstoreconnect.apple.com/apps).
3. Use `ios-archive` to check the local signature, team, bundle identifier and version. Use `ios-upload` to build and upload with Xcode. Wait for Apple to process the build and resolve any compliance questions. You can [submit manually for review](https://developer.apple.com/help/app-store-connect/manage-submissions-to-app-review/submit-an-app/) from the version page.
4. For API submission install [fastlane](https://docs.fastlane.tools/actions/upload_to_app_store/) and set `NABU_APPLE_API_JSON` to the path of its [App Store Connect API key JSON file](https://docs.fastlane.tools/app-store-connect-api/#using-fastlane-api-key-json-file) outside the checkout. Use `ios-submit` with the exact processed build. This requests review with automatic release on approval and leaves existing listing text and screenshots in place. Check the resulting state in App Store Connect.

## Mac connection

The Mac app's [system checks](../macos/README.md#local-commands-for-one-connection) report uptime, disk usage and process information for the current connection. Publishing runs on the owner's machine using its configured signing identities. A connected Mac alone does not grant the chat access to Xcode, a terminal or publisher keys.
