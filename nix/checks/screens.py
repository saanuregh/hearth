"""The cases of app.py about homes with several screens."""

import asyncio
import json

from phone import LAMPS, OFF, expect, same, until

# Where things stand on the upright window of 360 by 780.
OFF_OF_TWO = (290, 657)  # below two moods
SECOND_SCREEN = (100, 170)
AIR = (60, 345)  # the first number
EMPTY = (180, 600)  # nothing stands here on a page


async def keeps_its_screen(phone):
    """The one of the bedroom: its "Off" must never become the one of the whole home."""
    await phone.demo.stop()
    await phone.demo.start(situation="rooms")
    page, home = phone.page, phone.demo.url
    await phone.open("/?screen=bedroom")
    # Below the clock, which may move on meanwhile.
    bedroom = await phone.look(height=140, top=160)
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
        return same(await phone.look(height=140, top=160), bedroom)

    await until("and shows it again", back, 15)


async def hangs_on_a_wall(phone):
    """A kiosk stays awake, goes home when it is left, and takes a new build then, because it is never put away."""
    await phone.demo.stop()
    await phone.demo.start(situation="rooms")
    page = phone.page
    await page.add_init_script(
        """window.locks = [];
        const lock = () => { const held = new EventTarget(); held.release = () => held.dispatchEvent(new Event('release')); locks.push(held); return Promise.resolve(held) };
        Object.defineProperty(navigator, 'wakeLock', {value: {request: lock}})"""
    )

    async def locks():
        return await page.evaluate("locks.length")

    await phone.open()
    await phone.tap(LAMPS)
    expect("an ordinary screen lets the display sleep", await locks() == 0)

    await page.clock.install()
    await phone.open("/?screen=hall")
    expect(f"the display stays on: {await locks()} locks", await locks() == 1)
    await phone.show(False)
    await page.evaluate("locks[0].release()")
    await phone.show(True)

    async def again():
        return await locks() == 2

    await until("it stays on again after it was hidden", again)

    loads = []
    page.on("load", lambda _: loads.append(1))
    home = await phone.look(height=140, top=160)
    await phone.tap(AIR)
    expect("a page opens", not same(await phone.look(height=140, top=160), home))
    newer = await phone.demo.view("/api/live?screen=hall") | {"build": "another"}
    await page.route(
        "**/api/live*",
        lambda route: route.fulfill(
            content_type="text/event-stream",
            body="event: view\ndata: " + json.dumps(newer) + "\n\n",
        ),
    )
    await phone.show(False)
    await phone.show(True)
    await asyncio.sleep(0.7)
    await page.clock.run_for(50_000)
    await phone.tap(EMPTY)
    await page.clock.run_for(50_000)
    expect("nothing disturbs who uses it", not loads)
    await page.clock.run_for(15_000)

    async def loaded():
        return len(loads) == 1

    await until("left alone, it takes the new build", loaded, 5)
    await until("the app opens", phone.drawn)

    async def at_home():
        return same(await phone.look(height=140, top=160), home)

    await until("on the first screen", at_home)

    # It still gets the old page here, so it tries again, but not at once.
    await page.clock.run_for(65_000)
    await asyncio.sleep(1)
    expect("it does not load again and again", len(loads) == 1)
    await page.clock.fast_forward(600_000)

    async def tried_again():
        return len(loads) == 2

    await until("it tries again later", tried_again)
    await until("the app opens", phone.drawn)

    async def awake():
        return await locks() == 1

    await until("the display stays on", awake)
    await page.evaluate(
        "locks[0].addEventListener('release', () => locks[0].gone = true)"
    )
    newer.pop("kiosk")

    async def asleep():
        return await page.evaluate("locks[0].gone === true")

    await until("a screen that is no kiosk any more lets the display sleep", asleep)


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
