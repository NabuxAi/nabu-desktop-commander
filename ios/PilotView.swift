import SwiftUI
import UIKit
import WebKit

struct PilotView: UIViewRepresentable {
    func makeCoordinator() -> BoardDelegate { BoardDelegate() }

    func makeUIView(context: Context) -> WKWebView {
        let config = WKWebViewConfiguration()
        config.websiteDataStore = .nonPersistent()
        config.userContentController.add(context.coordinator, name: "exportPNG")
        let web = WKWebView(frame: .zero, configuration: config)
        web.navigationDelegate = context.coordinator
        web.isOpaque = false
        web.backgroundColor = UIColor(red: 0.04, green: 0.04, blue: 0.1, alpha: 1)
        guard let source = Bundle.main.url(forResource: "pilot", withExtension: "html"),
              var page = try? String(contentsOf: source, encoding: .utf8) else {
            web.loadHTMLString("<p>Missing pilot.html</p>", baseURL: nil)
            return web
        }
        page = page.replacingOccurrences(of: "<html lang=", with: "<html data-app=\"ios\" lang=")
            .replacingOccurrences(of: "target=\"_blank\"", with: "target=\"_self\"")
            .replacingOccurrences(of: "شروع صحبت", with: "دیکته با میکروفون صفحه‌کلید")
        web.loadHTMLString(page, baseURL: nil)
        return web
    }
    func updateUIView(_ web: WKWebView, context: Context) {}
    static func dismantleUIView(_ web: WKWebView, coordinator: BoardDelegate) {
        web.stopLoading()
        web.configuration.userContentController.removeScriptMessageHandler(forName: "exportPNG")
    }

    @MainActor final class BoardDelegate: NSObject, WKNavigationDelegate, WKScriptMessageHandler {
        func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction,
                     decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) {
            if action.navigationType == .other,
               action.request.url?.absoluteString == "about:blank" {
                decisionHandler(.allow)
                return
            }
            decisionHandler(.cancel)
            if action.navigationType == .linkActivated, action.sourceFrame.isMainFrame,
               let url = action.request.url, [
                "https://link.nabuxai.com/connect",
                "https://github.com/NabuxAi/nabu-desktop-commander/tree/release/ink-0.7.0-beta.3"
               ].contains(url.absoluteString) {
                UIApplication.shared.open(url)
            }
        }

        func userContentController(_ controller: WKUserContentController, didReceive message: WKScriptMessage) {
            let prefix = "data:image/png;base64,"
            guard message.name == "exportPNG", message.frameInfo.isMainFrame,
                  let value = message.body as? String, value.hasPrefix(prefix), value.utf8.count < 24000000,
                  let data = Data(base64Encoded: String(value.dropFirst(prefix.count))),
                  let image = UIImage(data: data), let web = message.webView,
                  var parent = web.window?.rootViewController else { return }
            while let next = parent.presentedViewController { parent = next }
            let share = UIActivityViewController(activityItems: [image], applicationActivities: nil)
            share.popoverPresentationController?.sourceView = web
            share.popoverPresentationController?.sourceRect = CGRect(x: web.bounds.midX, y: web.bounds.midY, width: 1, height: 1)
            parent.present(share, animated: true)
        }
    }
}
