"""Optional Chromium test using a local, synthetic panel. No account, camera or VPS."""
import os
import sys
import threading
from pathlib import Path
from types import SimpleNamespace as Obj

from playwright.sync_api import sync_playwright

scripts = Path(__file__).resolve().parents[1] / "scripts"
sys.path.insert(0, str(scripts))
from desk_dashboard import Dashboard


def check(browser):
    screen = dict(outputs=["eDP"], connector="eDP", logical_w=1600, logical_h=900)
    layout = Obj(roles={"controls": "eDP"}, personal=lambda _: True, screens=[screen])
    panel = Obj(controller=Obj(mode=True, reason="", camera=Obj(pipe=None), locked=False),
                screens=Obj(layout=layout, personal=lambda: True),
                presenting=Obj(get_active=lambda: False), control_error=False)
    device = dict(display_name="PRIVATE-CANARY", presence_status="connected",
                  capabilities=["mic"], last_seen_ago_ms=50, device_id="d", platform="linux")
    fix = dict(lat=28.5, lon=77.4, accuracy_m=50, timestamp=10, expires_utc=70000)
    desk = Dashboard(lambda: dict(devices=[device], jobs={}, calls=[], locations={"d": fix},
                                  approvals=0, now=10))
    page = browser.new_page()
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    stop = threading.Event()

    def heartbeat():
        while not stop.wait(.1):
            desk.update(panel)

    try:
        url = desk.issue(panel)
        assert url
        threading.Thread(target=heartbeat, daemon=True).start()
        page.set_default_timeout(8000)
        page.goto(url)
        page.locator("canvas").wait_for()
        page.get_by_text("PRIVATE-CANARY", exact=True).wait_for()
        panel.presenting.get_active = lambda: True
        page.get_by_text("PRIVATE-CANARY").first.wait_for(state="detached")
        assert "PRIVATE-CANARY" not in page.inner_text("body")
        page.goto((scripts / "desk_friends.html").as_uri())
        page.keyboard.press("1")
        assert "Player 2" in page.inner_text("body") or "cleared" in page.inner_text("body")
        page.get_by_text("Mystery", exact=True).click()
        for _ in range(3):
            page.get_by_text("Reveal a clue").click()
        page.get_by_text("B", exact=True).click()
        page.get_by_text("Build roulette", exact=True).click()
        page.get_by_text("Spin", exact=True).click()
        page.get_by_text("Memories", exact=True).click()
        page.locator("input").fill("One desk")
        page.get_by_text("Add", exact=True).click()
        page.get_by_text("Recap", exact=True).click()
        text = page.inner_text("body")
        assert "Mystery solved" in text and "One desk" in text and "using" in text
        assert "PRIVATE-CANARY" not in text
        page.reload()
        page.get_by_text("Recap", exact=True).click()
        assert "One desk" not in page.inner_text("body")
        assert not errors, errors
    finally:
        stop.set()
        desk.close()
        page.close()


if __name__ == "__main__":
    with sync_playwright() as pw:
        browser = pw.chromium.launch(executable_path=os.getenv("FRIDAY_CHROMIUM"), headless=True)
        check(browser)
        browser.close()
    print("Guest game and private dashboard passed")
