"""Drives Hearth's fake Tuya device with tinytuya, to prove that the fake, and so the driver tested against it, speaks the
real protocol. Everything stays on 127.0.0.1: no scan, no cloud."""

import json
import pathlib
import subprocess
import tempfile

import tinytuya

KEY = "0123456789abcdef"
ROOT = pathlib.Path(__file__).resolve().parents[2]


def expect(what, got, want):
    if got != want:
        raise AssertionError(f"{what}: {got!r}, not {want!r}")


def drive(lamp):
    bulb = tinytuya.BulbDevice(
        "invented-device",
        address="127.0.0.1",
        local_key=KEY,
        version=float(lamp["version"]),
        port=lamp["port"],
        connection_timeout=3,
        connection_retry_limit=1,
        connection_retry_delay=0,
    )
    if lamp["listed"]:
        bulb.set_dpsUsed({str(point): None for point in range(20, 25)})
    try:
        # The first query of a listed lamp is refused; tinytuya then asks for point 1 only, so the list is set again.
        status = bulb.status()
        if lamp["listed"]:
            expect("detected type", bulb.dev_type, "device22")
            bulb.set_dpsUsed({str(point): None for point in range(20, 25)})
            status = bulb.status()
        expect(
            "status",
            status.get("dps"),
            {"20": False, "21": "white", "22": 500, "23": 0, "24": "000003e803e8"},
        )
        bulb.turn_on()
        expect("switched", bulb.status()["dps"]["20"], True)
        bulb.set_brightness_percentage(45)
        expect("brightness", bulb.status()["dps"]["22"], 450)
        bulb.set_hsv(0.5, 1.0, 0.6)
        points = bulb.status()["dps"]
        expect("mode", points["21"], "colour")
        expect("colour", points["24"], "00b403e80258")
        # On one open connection as well, which is how the driver talks.
        bulb.set_socketPersistent(True)
        for on in (False, True):
            bulb.turn_onoff(on)
            expect("switched while connected", bulb.status()["dps"]["20"], on)
    finally:
        bulb.close()


def main():
    with tempfile.TemporaryDirectory() as scratch:
        fake = pathlib.Path(scratch) / "fake"
        subprocess.run(
            ["go", "build", "-o", fake, "./internal/tuya/tuyatest/serve"],
            cwd=ROOT,
            check=True,
        )
        with subprocess.Popen(
            [fake, KEY], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True
        ) as process:
            versions = set()
            for lamp in json.loads(process.stdout.readline()):
                try:
                    drive(lamp)
                except Exception as error:
                    kind = " with the query by list" if lamp["listed"] else ""
                    error.add_note(f"version {lamp['version']}{kind}")
                    raise
                versions.add(lamp["version"])
    print(f"{len(versions)} versions ok")


if __name__ == "__main__":
    main()
