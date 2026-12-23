"""What the cases of the web app share: the demo, a page of the app in Chromium, and waiting."""

import asyncio
import io
import json
import signal
import socket
import sys
import time
import urllib.request
from pathlib import Path

from PIL import Image, ImageChops, ImageStat
from playwright.async_api import Error

PROGRAM = (
    sys.argv[1]
    if len(sys.argv) > 1
    else str(Path(__file__).resolve().parents[2] / "build/hearth")
)

# Where things stand on the upright window of 360 by 780, for more than one file.
LAMPS = (56, 730)  # the bar under a page
OFF = (280, 726)


def free_port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


class Demo:
    def __init__(self):
        self.port = free_port()
        self.url = f"http://127.0.0.1:{self.port}"
        self.process = None

    async def start(self, program=PROGRAM, situation="evening"):
        self.process = await asyncio.create_subprocess_exec(
            program,
            "demo",
            "--listen",
            f"127.0.0.1:{self.port}",
            "--situation",
            situation,
            stdout=asyncio.subprocess.PIPE,
        )
        await self.process.stdout.readline()

    async def stop(self):
        if self.process and self.process.returncode is None:
            self.process.send_signal(signal.SIGCONT)
            self.process.kill()
            await self.process.wait()

    async def view(self, path="/api/live"):
        """The view as a new client gets it."""

        def read():
            with urllib.request.urlopen(self.url + path, timeout=5) as stream:
                for line in stream:
                    if line.startswith(b"data:") and b'"run"' in line:
                        return json.loads(line[5:])

        return await asyncio.to_thread(read)

    async def main(self):
        return (await self.view())["rows"][0]


class Phone:
    """A page of the app, and what it asked the server."""

    def __init__(self, page, demo):
        self.page, self.demo = page, demo
        self.changes, self.times, self.streams, self.errors = [], [], 0, []
        page.on("request", self.asked)
        page.on("pageerror", lambda e: self.errors.append(str(e)))
        page.on(
            "console",
            lambda m: (
                self.errors.append(m.text)
                if m.type == "error" and "panic" in m.text
                else None
            ),
        )

    def asked(self, request):
        if request.method == "POST":
            self.times.append(time.monotonic())
            self.changes.append(
                (request.url.removeprefix(self.demo.url), request.post_data_json)
            )
        elif request.url.endswith("/api/live"):
            self.streams += 1

    async def open(self, path="/"):
        await self.page.goto(self.demo.url + path)
        await until("the app opens", self.drawn)
        await asyncio.sleep(0.6)  # the first view and the fonts

    async def drawn(self):
        try:
            return await self.page.evaluate(
                "!!document.querySelector('.mygo-window canvas') && !document.getElementById('mygo-loading')"
            )
        except Error as error:
            if "context was destroyed" in error.message:  # on its way to the next page
                return False
            raise

    async def look(self, height=260, top=40):
        """The part of the first screen that changes with the page and the connection, without the lamps and the watts,
        which change by themselves."""
        return await self.page.screenshot(
            clip={"x": 0, "y": top, "width": 360, "height": height}
        )

    async def tap(self, at):
        await self.page.touchscreen.tap(*at)
        await asyncio.sleep(0.4)

    async def show(self, visible):
        """What a phone does when the app leaves the screen."""
        await self.page.evaluate(
            """(v) => { Object.defineProperty(document, 'visibilityState', {value: v ? 'visible' : 'hidden', configurable: true});
            Object.defineProperty(document, 'hidden', {value: !v, configurable: true}); document.dispatchEvent(new Event('visibilitychange')) }""",
            visible,
        )


async def until(what, true, within=30):
    """A case about speed gives its own limit; the usual one only ends a wait for what never comes."""
    async with asyncio.timeout(within) as limit:
        try:
            while not await true():
                await asyncio.sleep(0.05)
        except TimeoutError, asyncio.CancelledError:
            if limit.expired():
                raise AssertionError(f"not within {within} s: {what}") from None
            raise


def expect(what, true):
    if not true:
        raise AssertionError(what)


def same(a, b):
    a, b = (Image.open(io.BytesIO(x)).convert("L") for x in (a, b))
    return ImageStat.Stat(ImageChops.difference(a, b)).mean[0] < 0.5
