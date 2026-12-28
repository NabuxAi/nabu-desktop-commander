"""Exercise the real binary and a disposable agent over loopback on Linux."""
import json
import os
import socket
import subprocess
import sys
import tempfile
import time
import urllib.request
from contextlib import contextmanager
from pathlib import Path
from playwright.sync_api import expect, sync_playwright


@contextmanager
def running(*args, home):
    with subprocess.Popen(args, env={**os.environ, "HOME": str(home),
                                     "XDG_CONFIG_HOME": str(home)}) as proc:
        try:
            yield proc
        finally:
            if proc.poll() is None:
                proc.terminate()
                proc.wait(timeout=5)


def exercise(browser, base, binary, tmp):
    errors = []
    page = browser.new_page(locale="en-US", viewport={"width": 1280, "height": 900})
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.goto(base + "/landing")
    expect(page.locator(".hero-art")).to_be_visible()
    assert page.locator(".hero-art").evaluate("img => img.naturalWidth") > 250
    page.locator(".switch button").nth(1).click()
    expect(page.locator("#command")).to_have_text("sh ./run.sh connect --no-browser")
    page.locator("#lang").click()
    expect(page.locator("html")).to_have_attribute("dir", "rtl")
    page.set_viewport_size({"width": 360, "height": 820})
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    page.locator(".actions .primary").click()
    expect(page).to_have_url(base + "/")
    expect(page.locator("html")).to_have_attribute("lang", "fa")
    page.locator("#language").click()
    page.locator("#token").fill("incorrect")
    page.locator("#login").click()
    expect(page.locator("#notice")).not_to_be_empty()
    expect(page.locator("#app")).to_be_hidden()
    key = subprocess.check_output([binary, "local", "--data-dir", tmp, "--show-token"], text=True).strip()
    page.locator("#token").fill(key)
    page.locator("#token").press("Enter")
    expect(page.locator("#enroll")).to_be_visible()
    page.locator("#name").fill("Server · تست")
    page.locator("#enroll").click()
    with page.expect_download() as saved:
        page.locator("#savePair").click()
    config = tmp / "agent.json"
    saved.value.save_as(config)
    config.chmod(0o600)
    settings = json.loads(config.read_text())
    assert settings["token"] != key and settings["server"] == base
    assert not settings["allow_desktop_navigation"] and settings["execution_policy"] == "diagnostics"
    page.locator("#clearPair").click()
    expect(page.locator("#pair")).to_be_empty()
    with running(binary, "agent", "--config", config, home=tmp):
        expect(page.locator("#online")).to_have_text("1", timeout=15000)
        expect(page.locator("#devices")).to_contain_text("Agent ")
        expect(page.locator("#desktopForm")).to_be_hidden()
        page.locator('[data-check="system"]').click()
        expect(page.locator("#output")).to_contain_text("Exit: 0", timeout=20000)
        expect(page.locator("#jobs")).to_contain_text("Completed")
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        page.locator("#logout").click()
        expect(page.locator("#app")).to_be_hidden()
        expect(page.locator("#token")).to_have_value("")
        assert key not in page.content() and settings["token"] not in page.content()
    assert not errors, errors


if __name__ == "__main__":
    binary = str(Path(sys.argv[1]).resolve())
    with tempfile.TemporaryDirectory() as directory, sync_playwright() as pw:
        tmp = Path(directory)
        with socket.socket() as sock:
            sock.bind(("127.0.0.1", 0))
            port = str(sock.getsockname()[1])
        base = "http://127.0.0.1:" + port
        with running(binary, "local", "--port", port, "--data-dir", tmp, home=tmp) as gateway:
            for _ in range(100):
                try:
                    with urllib.request.urlopen(base + "/health", timeout=1) as response:
                        assert json.load(response)["status"] == "ok"
                    break
                except OSError:
                    assert gateway.poll() is None
                    time.sleep(.05)
            else:
                raise RuntimeError("Gateway failed to start")
            browser = pw.chromium.launch(executable_path=os.environ["CHROMIUM"]) if "CHROMIUM" in os.environ else pw.chromium.launch(channel="chrome")
            exercise(browser, base, binary, tmp)
            browser.close()
    print("PASS local dashboard, enrollment, diagnostic, result and sign-out")
