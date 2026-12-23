# Third-party notices

Nabu Commander is under the MIT licence in [LICENSE](LICENSE). The parts below come from other projects and keep their own licences.

## In this repository

### ios/skydive: phone control for iPhone

A reduced and partly modified copy of [skydive-ios](https://github.com/JuanQuenga/skydive-ios) at commit `10456012c84261a648005dc594c07bde4c5a5370`, which builds on [cell-use](https://github.com/Raynan00/cell-use).

Licence: Apache License 2.0, full text in [ios/skydive/LICENSE](ios/skydive/LICENSE). Its notice:

```
cell-use
Copyright 2026 Raynan Wuyep and cell-use contributors.

Original project code is licensed under the Apache License, Version 2.0.
Third-party components retain their own licenses and copyright notices.
See THIRD_PARTY_NOTICES.md and Licenses/.
```

The two files it names are [ios/skydive/THIRD_PARTY_NOTICES.md](ios/skydive/THIRD_PARTY_NOTICES.md) and [ios/skydive/Licenses](ios/skydive/Licenses). What was left out and what was changed is in [ios/skydive/UPSTREAM.md](ios/skydive/UPSTREAM.md).

Nabu Commander is not affiliated with these projects, OpenAI or Apple.

## Fetched at build time, not in this repository

The scripts in `ios/skydive` download these when someone builds or tests the native part. `ios/skydive/Patches` and `ios/skydive/Scripts` contain changes to their source, with short excerpts of it.

| Component | Version | Licence |
|---|---|---|
| [DeviceHub iOS](https://github.com/JaviSoto/device-hub-ios) | commit `1fcdfb0a6799b62f05625d0cbb359bec57256b94` | MIT, Copyright (c) 2026 Javier Soto. Text in [ios/skydive/Licenses/DeviceHub-MIT.txt](ios/skydive/Licenses/DeviceHub-MIT.txt). |
| [idevice](https://github.com/jkcoxson/idevice), patched | commit `a64b8867815b3da17b5c927531bdba877e8456ef`, pinned by DeviceHub | MIT, Copyright 2026 Jackson Coxson. The text comes with the DeviceHub download, as `Licenses/idevice-MIT.txt`. |

Two more groups are downloaded and become part of an app built from this code:

- 15 Swift packages, listed in `ios/skydive/Runtime/Package.swift`. `swift-collections` and `swift-syntax` are under Apache-2.0 with the Swift Runtime Library Exception, the others under MIT. The DeviceHub download has the full texts for these versions in `Licenses/Swift.md`.
- Rust crates such as `tokio`, `rustls` and `ring`, listed in DeviceHub's `Rust/Cargo.lock` as changed by `ios/skydive/Patches/devicehub-cargo-lock.patch`. They are compiled into `DeviceHubFFI.xcframework`. DeviceHub's notices do not name them, and their licences have not been collected here.

An app must ship the licences of both groups together with the texts above.
