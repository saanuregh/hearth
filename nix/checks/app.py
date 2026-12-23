"""Drives the web app in Chromium against `hearth demo`: the parts that only a real browser has.

Run in the dev shell, after `make`: python3 nix/checks/app.py [the hearth program [the names of some cases]]
"""

import asyncio
import json
import os
import signal
import sys
from contextlib import asynccontextmanager

from phone import Demo, Phone, expect, same, until
from playwright.async_api import async_playwright

PHONE = {
    "viewport": {"width": 360, "height": 780},
    "device_scale_factor": 2,
    "has_touch": True,
    "is_mobile": True,
}
LAPTOP = {"viewport": {"width": 1180, "height": 760}}

# Where things stand on the 360 by 780 phone. The layout test of internal/ui keeps them from overlapping.
MAIN = (69, 660)
MAIN_MORE = (69, 545)
WHITES = (130, 351)
POWER = (270, 345)
WEATHER = (200, 182)
LAMPS = (56, 730)  # the bar under a page
ABOVE_LAMPS = (180, 200)
PLUG = (112, 227)  # its name on the page Power
MONTH = (219, 405)  # on the page of a chart
OFF = (280, 726)
OFF_OF_TWO = (290, 657)  # below two moods
SECOND_SCREEN = (100, 170)

# And on the 1180 by 760 laptop.
LAPTOP_MAIN = (287, 690)
NEW_TASK = (740, 338)


async def opens_and_closes_a_page(phone):
    await phone.open()
    home = await phone.look()
    await phone.tap(POWER)
    expect("a page opens", not same(await phone.look(), home))
    await phone.page.go_back()
    await asyncio.sleep(0.5)
    expect("the system's Back closes the page", same(await phone.look(), home))
    for _ in range(3):  # opened and closed faster than the browser goes back
        await phone.page.touchscreen.tap(*POWER)
        await phone.page.touchscreen.tap(30, 58)
    await asyncio.sleep(0.8)
    expect(
        "the entries of the browser's history do not pile up",
        await phone.page.evaluate("history.length") <= 3,
    )


async def goes_back_page_by_page(phone):
    await phone.open()
    home = await phone.look()
    await phone.tap(POWER)
    title = {"x": 0, "y": 30, "width": 200, "height": 50}
    power = await phone.page.screenshot(clip=title)
    await phone.tap(PLUG)
    chart = await phone.page.screenshot(clip=title)
    expect("a chart opens", not same(chart, power))
    await phone.page.go_back()
    await asyncio.sleep(0.5)
    expect(
        "Back leads to the page before",
        same(await phone.page.screenshot(clip=title), power),
    )
    await phone.page.go_back()
    await asyncio.sleep(0.5)
    expect("and then to the first screen", same(await phone.look(), home))


async def says_when_a_touch_is_lost(phone):
    await phone.open()
    # "Not done" leaves this part as it is, "No connection" empties it.
    above_the_message = 180
    home = await phone.look(above_the_message)
    phone.demo.process.send_signal(signal.SIGSTOP)
    async with phone.page.expect_event(
        "requestfailed", lambda r: r.method == "POST", timeout=30_000
    ):
        await phone.tap(OFF)

    async def said():
        return not same(await phone.look(above_the_message), home)

    # Counted from the request's end, which a slow machine reaches late.
    await until("a touch that did not arrive ends in No connection", said, 5)
    phone.demo.process.send_signal(signal.SIGCONT)

    async def back():
        return same(await phone.look(above_the_message), home)

    await until("and the home comes back", back, 12)


async def raises_the_lamps(phone):
    await phone.open()
    home = await phone.look()
    await phone.tap(WEATHER)
    page = await phone.look()
    await phone.tap(LAMPS)
    expect("the page dims", not same(await phone.look(), page))
    await phone.page.go_back()
    await asyncio.sleep(0.5)
    expect("Back puts the lamps away first", same(await phone.look(), page))
    await phone.tap(LAMPS)
    await phone.tap(MAIN)
    await until("a raised lamp works", lambda: asyncio.sleep(0, bool(phone.changes)))
    await phone.tap(ABOVE_LAMPS)
    expect("so does a touch on the page", same(await phone.look(), page))
    await phone.page.go_back()
    await asyncio.sleep(0.5)
    expect("then Back closes the page", same(await phone.look(), home))


async def reads_a_chart(phone):
    await phone.open()
    await phone.tap(POWER)
    chart = "**/api/chart/power-pc.power?span="
    async with phone.page.expect_response(chart + "day") as day:
        await phone.tap(PLUG)
    shown = await (await day.value).json()
    expect(f"the plug has a day: {shown['title']}", len(shown["moments"]) > 0)
    async with phone.page.expect_response(chart + "month*") as month:
        await phone.tap(MONTH)
    shown = await (await month.value).json()
    expect("and a month", shown["shape"] == "bars" and shown["parts"] >= 28)

    # A finger reads one bar while it is down.
    before = await phone.look()
    touch = await phone.page.context.new_cdp_session(phone.page)
    for kind, at in (("touchStart", 40), ("touchMove", 60)):
        await touch.send(
            "Input.dispatchTouchEvent",
            {"type": kind, "touchPoints": [{"x": at, "y": 260}]},
        )
    await asyncio.sleep(0.3)
    expect("it says which day", not same(await phone.look(), before))
    await touch.send(
        "Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []}
    )
    await asyncio.sleep(0.3)
    expect("and lets go of it", same(await phone.look(), before))


async def drags_with_a_finger(phone):
    await phone.open()
    touch = await phone.page.context.new_cdp_session(phone.page)
    x, y = MAIN

    async def send(kind, y=None):
        await touch.send(
            "Input.dispatchTouchEvent",
            {"type": kind, "touchPoints": [] if y is None else [{"x": x, "y": y}]},
        )

    before = (await phone.demo.main())["level"]
    await send("touchStart", y)
    for i in range(30):
        await send("touchMove", y - 2 * i)
        await asyncio.sleep(0.02)
    await send("touchEnd")

    async def follows():
        return (await phone.demo.main())["level"] > before + 20

    await until("the lamp follows the finger", follows)
    expect("a drag sends some changes", len(phone.changes) >= 2)
    between = (phone.times[-1] - phone.times[0]) / (len(phone.times) - 1)
    expect(f"and at most ten a second, not one every {between:.3f} s", between > 0.09)


async def drags_sideways(phone):
    await phone.open()
    await phone.tap(MAIN_MORE)
    await asyncio.sleep(0.5)
    touch = await phone.page.context.new_cdp_session(phone.page)
    x, y = WHITES
    await touch.send(
        "Input.dispatchTouchEvent",
        {"type": "touchStart", "touchPoints": [{"x": x, "y": y}]},
    )
    for i in range(30):
        await touch.send(
            "Input.dispatchTouchEvent",
            {"type": "touchMove", "touchPoints": [{"x": x + 5 * i, "y": y}]},
        )
        await asyncio.sleep(0.02)
    await touch.send(
        "Input.dispatchTouchEvent", {"type": "touchEnd", "touchPoints": []}
    )

    async def cool():
        [pin] = (await phone.demo.view())["light"]["light-main"]["pins"]
        return pin.get("white") and pin["x"] > 0.6

    await until("the white follows the finger to the cool end", cool)


async def drags_with_a_mouse(phone):
    await phone.open()
    mouse, (x, y) = phone.page.mouse, LAPTOP_MAIN
    await mouse.move(x, y)
    before = (await phone.demo.main())["level"]
    await mouse.down()
    for i in range(20):
        await mouse.move(x, y - 3 * i)
        await asyncio.sleep(0.02)
    await mouse.up()

    async def follows():
        return (await phone.demo.main())["level"] != before

    await until("the lamp follows the mouse", follows)


async def switches_off(phone):
    await phone.open()
    await phone.tap(OFF)

    async def dark():
        return not any(
            row["on"] for row in (await phone.demo.view())["rows"] if "on" in row
        )

    await until("the lamps go out", dark)


async def rests_while_hidden(phone):
    await phone.open()
    expect("one stream", phone.streams == 1)
    await phone.show(False)
    await asyncio.sleep(1.5)
    expect("no stream while hidden", phone.streams == 1)
    await phone.show(True)
    await asyncio.sleep(0.5)
    expect("a stream again when shown", phone.streams == 2)


async def survives_a_restart(phone):
    await phone.open()
    home = await phone.look()
    await phone.demo.stop()
    await asyncio.sleep(3)
    expect("a short interruption shows nothing", same(await phone.look(), home))
    await asyncio.sleep(9)
    lost = await phone.look()
    expect("a long one says that there is no connection", not same(lost, home))
    await phone.demo.start()

    async def back():
        return same(await phone.look(), home)

    await until("the screens return by themselves", back, 12)


async def notices_a_silent_stream(phone):
    await phone.open()
    phone.demo.process.send_signal(signal.SIGSTOP)

    async def another():
        return phone.streams >= 2

    await until("25 s of silence open another stream", another, 40)
    phone.demo.process.send_signal(signal.SIGCONT)
    await asyncio.sleep(7)
    await phone.tap(OFF)
    expect("and then it works", len(phone.changes) == 1)


async def starts_without_a_network(phone):
    await phone.open()
    home = await phone.look()
    await phone.page.evaluate("navigator.serviceWorker.ready")

    async def kept():
        return await phone.page.evaluate(
            "caches.keys().then(async k => k.length == 1 && (await (await caches.open(k[0])).keys()).length == 5)"
        )

    await until("the app is kept", kept)
    await phone.demo.stop()
    await phone.page.reload()
    await until("the app opens without a server", phone.drawn)
    await phone.demo.start()

    async def connected():
        return same(await phone.look(), home)

    await until("and connects when there is one", connected, 15)
    urls = await phone.page.evaluate(
        "caches.keys().then(async k => (await (await caches.open(k[0])).keys()).map(r => new URL(r.url).pathname))"
    )
    expect(
        "nothing about the home is kept",
        not any(u.startswith(("/api", "/login")) for u in urls),
    )


async def takes_a_new_build(phone):
    await phone.open()
    loads = []
    phone.page.on("load", lambda _: loads.append(1))
    await phone.page.route(
        "**/api/live",
        lambda route: route.fulfill(
            content_type="text/event-stream",
            body="event: view\ndata: " + json.dumps(newer) + "\n\n",
        ),
    )
    newer = await phone.demo.view() | {"build": "another"}
    await phone.show(False)
    await phone.show(True)
    await asyncio.sleep(0.7)
    expect("a new build does not disturb who looks", not loads)
    await phone.show(False)
    await asyncio.sleep(1.5)
    expect("it is loaded once nobody looks", len(loads) == 1)


async def runs_a_shortcut_once(phone):
    await phone.open("/?mood=film")
    await asyncio.sleep(0.5)
    expect(
        "the shortcut sends one change",
        [c[0] for c in phone.changes] == ["/api/things/film"],
    )
    expect("the address forgets it", phone.page.url == phone.demo.url + "/")
    await phone.page.reload()
    await asyncio.sleep(2)
    expect("a reload does not repeat it", len(phone.changes) == 1)
    await phone.open("/?mood=nothing-of-the-kind")
    expect("an unknown one does nothing", len(phone.changes) == 1)


async def obeys_no_link(phone):
    """Another site may open Hearth, but not make it do something."""
    await phone.open()  # so that the service worker is there
    await phone.page.evaluate("navigator.serviceWorker.ready")
    link = f"<a href='{phone.demo.url}/?mood=film' style='position:fixed;inset:0'>a kitten</a>"
    await phone.page.route(
        "http://elsewhere.test/",
        lambda route: route.fulfill(content_type="text/html", body=link),
    )
    await phone.page.goto("http://elsewhere.test/")
    await phone.page.click("a")
    await until("Hearth opens", phone.drawn)
    await asyncio.sleep(1)
    expect(f"the link changed something: {phone.changes}", not phone.changes)


async def says_why_a_sign_in_failed(phone):
    await phone.open()
    await phone.page.goto(
        phone.demo.url + "/login/google/callback?error=access_denied&state=unknown"
    )
    await until("the app comes back", phone.drawn)
    await asyncio.sleep(0.8)
    failed = await phone.look()
    expect("the address keeps nothing of it", phone.page.url == phone.demo.url + "/")
    expect(
        "the reason is forgotten once read",
        "hearth-problem" not in await phone.page.evaluate("document.cookie"),
    )
    await phone.open("/?page=accounts")
    expect("and it was shown", not same(await phone.look(), failed))


async def signs_in(phone):
    await phone.open()
    await phone.page.evaluate("navigator.serviceWorker.ready")
    answer = await phone.page.goto(phone.demo.url + "/login/google")
    await until("the sign-in comes back to the app", phone.drawn)
    expect(
        "it passes the service worker",
        not answer.from_service_worker or "/login" not in answer.url,
    )
    expect("the address keeps nothing of it", phone.page.url == phone.demo.url + "/")


async def types_a_task(phone):
    await phone.open()
    tasks = len(
        [i for i in (await phone.demo.view())["day"]["items"] if i.get("taskID")]
    )
    await phone.page.mouse.click(*NEW_TASK)
    await phone.page.keyboard.type("Water 1 plant")
    await phone.page.keyboard.press("Enter")
    await asyncio.sleep(1)
    now = [i for i in (await phone.demo.view())["day"]["items"] if i.get("taskID")]
    expect(
        "the task is there",
        len(now) == tasks + 1 and any(i["title"] == "Water 1 plant" for i in now),
    )
    expect("typing 1 is no shortcut for a mood", len(phone.changes) == 1)


async def turns_sideways(phone):
    await phone.open()
    upright = await phone.look()
    await phone.page.set_viewport_size({"width": 780, "height": 360})
    await asyncio.sleep(1)
    await phone.page.set_viewport_size({"width": 360, "height": 780})
    await asyncio.sleep(1)
    expect("turning back shows the same", same(await phone.look(), upright))
    await phone.tap(OFF)
    expect("and it still works", len(phone.changes) == 1)


async def unpacks_every_format(phone):
    await phone.open()
    programs = set()
    for form in ("br", "zstd", "gzip", "identity"):
        await phone.page.set_extra_http_headers({"Accept-Encoding": form})
        came, program = await phone.page.evaluate(
            """async () => {
                const answer = await fetch("/hearth.wasm", { cache: "no-store" });
                const program = await answer.arrayBuffer();
                await WebAssembly.compile(program);
                const hash = new Uint8Array(await crypto.subtle.digest("SHA-256", program));
                return [answer.headers.get("Content-Encoding") ?? "identity", hash.join()];
            }"""
        )
        expect(f"asked for {form}, came as {came}", came == form)
        programs.add(program)
    expect("each holds the same program", len(programs) == 1)


async def keeps_its_screen(phone):
    """The panel in the bedroom: its "Off" must never become the one of the whole home."""
    await phone.demo.stop()
    await phone.demo.start(situation="rooms")
    page, home = phone.page, phone.demo.url
    await phone.open("/?screen=bedroom")
    bedroom = await phone.look()
    expect("the address stays", page.url == home + "/?screen=bedroom")
    manifest = await page.evaluate(
        "fetch(document.querySelector('link[rel=manifest]').href).then(a => a.json())"
    )
    expect(
        f"it installs as {manifest['start_url']}",
        manifest["start_url"] == "/?screen=bedroom"
        and manifest["shortcuts"][0]["url"] == "/?mood=sleep&screen=bedroom",
    )
    await phone.tap(OFF_OF_TWO)
    expect(
        f"Off is for the bedroom: {phone.changes}",
        phone.changes == [("/api/things/bedroom?screen=bedroom", {"on": False})],
    )
    await phone.open("/?mood=sleep&screen=bedroom")
    expect("a shortcut keeps it", page.url == home + "/?screen=bedroom")
    expect("and works", phone.changes[-1][0] == "/api/things/sleep?screen=bedroom")

    await page.evaluate("navigator.serviceWorker.ready")
    await page.goto(home + "/login/google?screen=bedroom")
    await until("the sign-in comes back to the app", phone.drawn)
    expect("to the same screen", page.url == home + "/?screen=bedroom")
    await phone.demo.stop()
    await page.reload()
    await until("the app opens without a server", phone.drawn)
    expect("still for the bedroom", page.url == home + "/?screen=bedroom")
    await phone.demo.start(situation="rooms")

    async def back():
        return same(await phone.look(), bedroom)

    await until("and shows it again", back, 15)


async def offers_known_screens(phone):
    await phone.demo.stop()
    await phone.demo.start(situation="rooms")
    await phone.open("/?screen=attic")
    before = len(phone.changes)
    await phone.tap(OFF)
    expect("there is no lamp to touch", len(phone.changes) == before)
    async with phone.page.expect_navigation():
        await phone.page.touchscreen.tap(*SECOND_SCREEN)
    await until("the chosen one opens", phone.drawn)
    expect("by its address", phone.page.url == phone.demo.url + "/?screen=bedroom")


CASES = {
    opens_and_closes_a_page: PHONE,
    raises_the_lamps: PHONE,
    goes_back_page_by_page: PHONE,
    says_when_a_touch_is_lost: PHONE,
    reads_a_chart: PHONE,
    drags_with_a_finger: PHONE,
    drags_sideways: PHONE,
    drags_with_a_mouse: LAPTOP,
    obeys_no_link: PHONE,
    says_why_a_sign_in_failed: PHONE,
    switches_off: PHONE,
    rests_while_hidden: PHONE,
    survives_a_restart: PHONE,
    notices_a_silent_stream: PHONE,
    starts_without_a_network: PHONE,
    takes_a_new_build: PHONE,
    runs_a_shortcut_once: PHONE,
    signs_in: PHONE,
    types_a_task: LAPTOP,
    turns_sideways: PHONE,
    unpacks_every_format: PHONE,
    keeps_its_screen: PHONE,
    offers_known_screens: PHONE,
}


@asynccontextmanager
async def started(browser, device):
    demo = Demo()
    context = await browser.new_context(**device)
    try:
        await demo.start()
        yield Phone(await context.new_page(), demo)
    finally:
        await context.close()
        await demo.stop()


async def run(browser, few, case, device):
    async with few:
        try:
            async with started(browser, device) as phone:
                try:
                    await case(phone)
                    expect(f"no error on the page: {phone.errors}", not phone.errors)
                except Exception:
                    if folder := os.environ.get("HEARTH_PICTURES"):
                        await phone.page.screenshot(
                            path=f"{folder}/{case.__name__}.png"
                        )
                    raise
        except Exception as error:  # noqa: BLE001 — every case is reported
            print(f"FAILED {case.__name__}: {error}")
            return False
    print(f"ok     {case.__name__}")
    return True


async def main():
    # Software drawing keeps a processor busy, and a crowded machine misses the limits.
    few = asyncio.Semaphore(min(6, max(1, os.process_cpu_count() // 2)))
    async with async_playwright() as p:
        browser = await p.chromium.launch(
            executable_path=os.environ["CHROMIUM"],
            args=["--use-angle=swiftshader", "--enable-unsafe-swiftshader"],
        )
        results = await asyncio.gather(
            *(
                run(browser, few, case, device)
                for case, device in CASES.items()
                if case.__name__ in (sys.argv[2:] or case.__name__)
            )
        )
        await browser.close()
    print(f"{results.count(True)} ok, {results.count(False)} failed")
    return not all(results)


if __name__ == "__main__":
    sys.exit(asyncio.run(main()))
