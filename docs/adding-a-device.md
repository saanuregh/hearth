# Adding a device

A new kind of device or service is a package, a test and one line. Screens, moods, the config and the checks need no change.

## 1. A `home.Kind`

```go
// Package shelly speaks to Shelly plugs.
package shelly

var Plug = home.Kind{Name: "shelly-plug", Title: "Plug", New: newPlug}

func newPlug(o home.Options) (home.Driver, error) {
	var s struct{ Address string }
	if err := o.Decode(&s); err != nil {
		return nil, err
	}
	return &plug{address: s.Address}, nil
}
```

`New` reads the thing's own keys and contacts nothing, because `hearth check` calls it too. A driver has two methods, described in
[`internal/home/driver.go`](../internal/home/driver.go):

- `Caps()` says what the thing can do. The screens, the history with its charts, and the checks of the config follow from it.
- `Run(ctx, session)` holds one connection. It publishes every state it learns and takes commands. When the connection ends it
  returns the reason, and the hub runs it again a little later.

Three rules:

- Publish only what the device reported, never what it was asked for.
- Call a command done only after publishing the state it led to.
- Leave out what you do not know. Unknown is not zero.

[`internal/weather`](../internal/weather) is the smallest driver, [`internal/miio`](../internal/miio) a small one with commands.

## 2. A test against a fake

Write a small fake of the device, and let [`drivertest`](../internal/home/drivertest/drivertest.go) check the driver against it. It
tests what the hub relies on: that states are declared, commands are confirmed, silence is noticed and everything stops. Tests
never contact a real device.

## 3. One line

Add `shelly.Plug` to `kinds` in [`cmd/hearth/drivers.go`](../cmd/hearth/drivers.go), and its keys to [config.md](config.md).

A service with a sign-in also needs a `login.Provider` and one line in `cmd/hearth/logins.go`;
[`internal/spotify`](../internal/spotify) shows both.
