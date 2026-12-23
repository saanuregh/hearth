"""Lets python-miio read and switch our fake purifier, so that the fake is proven by code we did not write.

Run in the dev shell: python3 nix/checks/miio.py
"""

import logging
import subprocess
import sys
import tempfile
from pathlib import Path

# Run as a script, this folder comes first on the path, and this file would hide the package of the same name.
sys.path.pop(0)

from miio import AirPurifierMiot, DeviceException

ROOT = Path(__file__).resolve().parents[2]
# python-miio always says hello on port 54321. An address of its own keeps clear of a demo on 127.0.0.1.
ADDRESS = "127.0.0.2"
PORT = 54321
TOKEN = "00112233445566778899aabbccddeeff"  # miiotest.Token
MODEL = "zhimi.airp.mb5"


def expect(what, got, want):
    if got != want:
        raise SystemExit(f"{what} is {got!r}, not {want!r}")


def connect(token):
    return AirPurifierMiot(ADDRESS, token, model=MODEL, timeout=2)


def value(device, siid, piid):
    [item] = device.get_property_by(siid, piid)
    expect(f"code of {siid}/{piid}", item["code"], 0)
    return item["value"]


def check():
    device = connect(TOKEN)
    info = device.info(skip_cache=True)
    expect("model", info.model, MODEL)

    status = device.status()
    expect("power", status.power, "on")
    expect("humidity", status.humidity, 48)
    expect("temperature", status.temperature, 23.5)
    expect("PM2.5", status.aqi, 7)
    expect("filter life", status.filter_life_remaining, 82)

    device.off()
    expect("power after off", value(device, 2, 1), False)
    expect("motor speed after off", value(device, 9, 1), 0)
    device.on()
    expect("power after on", value(device, 2, 1), True)
    for mode in (1, 3, 0):
        [item] = device.set_property_by(2, 4, mode)
        expect("code of setting the mode", item["code"], 0)
        expect("mode", value(device, 2, 4), mode)
    [item] = device.set_property_by(2, 4, 9)
    expect("code of a mode that does not exist", item["code"], -4005)

    logging.disable()  # the library logs the timeout expected here
    try:
        connect(TOKEN[::-1]).send("miIO.info", retry_count=0)
    except DeviceException:
        pass
    else:
        raise SystemExit("the fake answered another token")


def main():
    with tempfile.TemporaryDirectory() as scratch:
        program = Path(scratch) / "serve"
        source = "internal/miio/miiotest/serve/main.go"
        subprocess.run(["go", "build", "-o", program, source], cwd=ROOT, check=True)
        # The fake ends when its standard input closes, also when this check crashes.
        with subprocess.Popen(
            [program, f"{ADDRESS}:{PORT}"],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            text=True,
        ) as fake:
            expect("port of the fake", fake.stdout.readline().strip(), str(PORT))
            check()
        expect("exit code of the fake", fake.returncode, 0)
    print("miio ok")


if __name__ == "__main__":
    main()
