"""Masterdisplay and stand tablet with real aim paths and synthetic scores.

    go build -o srdashboard.exe .
    # server on the ports below, then:
    python scripts/capture_zielweg_screenshots.py
"""
from __future__ import annotations

import os
from pathlib import Path

from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parent.parent
OUT = Path(os.environ.get("SRDASH_SCREENSHOT_DIR", ROOT / "screenshots"))
BASE = os.environ.get("SRDASH_URL", "http://127.0.0.1:8091")


def shot(page, name):
    dest = OUT / name
    page.screenshot(path=str(dest), full_page=False)
    print("wrote", dest, dest.stat().st_size)


def wait_traces(page, timeout=20000):
    page.wait_for_function(
        """() => document.querySelectorAll('.target-trace-line').length >= 1""",
        timeout=timeout,
    )


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    with sync_playwright() as p:
        browser = p.chromium.launch()
        master = browser.new_page(viewport={"width": 1920, "height": 1080})
        master.goto(BASE + "/", wait_until="domcontentloaded", timeout=30000)
        master.wait_for_selector(".range-panel svg.target-svg-root", timeout=20000)
        wait_traces(master)
        master.wait_for_timeout(600)
        shot(master, "sids-zielweg-master.png")

        shooter = browser.new_page(viewport={"width": 1280, "height": 800})
        shooter.goto(BASE + "/1/", wait_until="domcontentloaded", timeout=30000)
        shooter.wait_for_selector("svg.target-svg-root", timeout=20000)
        wait_traces(shooter)
        shooter.wait_for_timeout(500)
        shot(shooter, "sids-zielweg-shooter.png")
        browser.close()


if __name__ == "__main__":
    main()
