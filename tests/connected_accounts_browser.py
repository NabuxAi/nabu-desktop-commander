"""Render the real dashboard with isolated, in-memory Nabu sessions."""
import os
from pathlib import Path
from playwright.sync_api import expect, sync_playwright

SOURCE = (Path(__file__).resolve().parents[1] / "src" / "dashboard.html").read_text()
HTML = SOURCE.replace('<html lang="en">', '<html lang="en" data-interface="cloud">', 1)
ORIGIN = "https://commander.test"


def run_case(browser, width, theme):
    page = browser.new_page(viewport={"width": width, "height": 850}, color_scheme=theme)
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    session = {"account": "", "enabled": True, "fail": False}
    labels = {"A": "Work account", "B": "حساب شخصی"}

    def handle(route):
        request = route.request
        if not request.url.startswith(ORIGIN + "/"):
            return route.abort()
        path = request.url[len(ORIGIN):]
        if path.startswith("/web/"):
            file = Path(__file__).resolve().parents[1] / "src" / "web" / Path(path).name
            return route.fulfill(path=file)
        if path == "/connect":
            return route.fulfill(body=HTML, content_type="text/html")
        if path == "/auth/nabu/status":
            return route.fulfill(json={
                "enabled": session["enabled"],
                "authenticated": bool(session["account"]),
                "active_account": session["account"],
                "accounts": [{"id": k, "label": v} for k, v in labels.items()]
                            if session["account"] else [],
            })
        if path == "/auth/nabu/switch":
            assert request.method == "POST" and request.post_data_json == {"account": "B"}
            if session["fail"]:
                return route.fulfill(status=403, json={})
            session["account"] = "B"
        if path == "/auth/nabu/logout":
            session["account"] = ""
        if path.startswith("/v1/workspace/"):
            assert request.headers.get("x-nabu-account") == session["account"]
            if path.endswith("/devices"):
                device = {"id": "device" + session["account"], "name": "Laptop " + session["account"],
                          "os": "darwin", "desktop_actions": []}
                return route.fulfill(json=[{"device": device, "online": True}])
            if path.endswith("/jobs"):
                return route.fulfill(json=[])
            if path.endswith(("/billing", "/usage")):
                return route.fulfill(json={"used": 0, "limit": 10000, "month": "December"})
        return route.fulfill(json={})

    page.route("**/*", handle)
    page.goto(ORIGIN + "/connect")
    expect(page.locator("#ssoBox")).to_be_visible()
    expect(page.locator("#alternateSignIn")).to_be_visible()
    expect(page.locator("#alternateSignIn")).to_have_attribute("href", "/auth/nabu/login?add=1")
    expect(page.locator("#accounts")).to_be_hidden()
    session["account"] = "A"
    page.reload()
    expect(page.locator(".account-item")).to_have_count(2)
    expect(page.locator(".account-item").first).to_contain_text(labels["A"])
    expect(page.locator("#devices")).to_contain_text("Laptop A")
    expect(page.locator(".account-add")).to_have_attribute("href", "/auth/nabu/login?add=1")
    for selector in ("#accounts", ".account-add", ".account-item button"):
        box = page.locator(selector).bounding_box()
        assert box and box["x"] >= 0 and box["x"] + box["width"] <= width + 1, (selector, box)
    page.locator("#accounts").screenshot(path=f"accounts-{width}.png")
    session["fail"] = True
    page.locator(".account-item button").click()
    expect(page.locator("#accountFeedback")).to_contain_text("Could not switch")
    expect(page.locator("#accountPicker")).to_have_value("A")
    session["fail"] = False
    with page.expect_navigation():
        page.locator(".account-item button").click()
    expect(page.locator(".account-item").first).to_contain_text(labels["B"])
    expect(page.locator("#devices")).to_contain_text("Laptop B")
    expect(page.locator("#devices")).not_to_contain_text("Laptop A")
    page.locator("#logout").click()
    expect(page.locator("#ssoBox")).to_be_visible()
    expect(page.locator("#accountList")).to_be_empty()
    expect(page.locator("#devices")).to_be_empty()
    session["enabled"] = False
    page.reload()
    expect(page.locator("#authStatus")).to_contain_text("unavailable")
    expect(page.locator("#alternateSignIn")).to_be_hidden()
    assert not errors, errors
    page.close()


if __name__ == "__main__":
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.environ["CHROMIUM"]) if "CHROMIUM" in os.environ else pw.chromium.launch(channel="chrome")
        for viewport in (320, 390, 1280):
            run_case(browser, viewport, "light" if viewport == 320 else "dark")
        browser.close()
