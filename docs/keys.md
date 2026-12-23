# Keys

Local devices encrypt what they say, and only their maker's cloud knows the key. You fetch each key once. A Tuya key changes
when you pair the device again. Keep keys as you keep passwords.

## Tuya: device id and local key

Devices from the Smart Life or Tuya app, whatever brand is on the box. [tinytuya](https://github.com/jasonacox/tinytuya#setup-wizard---getting-local-keys)
has a wizard and explains the free developer account it needs:

```sh
python3 -m tinytuya wizard
```

Do not let it scan your network, or run it on a machine that can reach the devices. It writes `devices.json`, with an `id` and
a `key` for each device. Copy what you need, then delete that file.

## Xiaomi: token

[Xiaomi Cloud Tokens Extractor](https://github.com/PiotrMachowski/Xiaomi-cloud-tokens-extractor) signs in to your Xiaomi account and
lists the token of each device.

## Ask the device

Write the keys to the secrets file, under the ids you will use. Then ask each device what it is. This only reads:

```sh
hearth probe desk-lamp 192.0.2.11 the-device-id --secrets secrets.toml   # Tuya
hearth probe purifier 192.0.2.31 --secrets secrets.toml                   # Xiaomi
```

It finds the protocol version and prints the block for the config.

## Weather

Make a free key at [pirateweather.net](https://pirateweather.net). It stands under `[keys]` with the id of the weather thing.
