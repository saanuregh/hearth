# Measurements

Taken on 23 December 2026 on a laptop, with `hearth demo` (the server together with its simulated devices) and Chromium at the
size of a phone. The web app ran on the laptop's graphics chip, not on a phone.

| What | Result |
| --- | --- |
| Memory of the server | 20 MB at rest, 23 MB with a phone connected |
| Processor time of the server | none measurable in 10 s without a client |
| The program | 20 MB, with the web app inside in three formats |
| Download of the web app | 3.0 MB as brotli, 3.2 MB as zstd or 4.1 MB as gzip; once, then kept by the browser |
| Opening the app again | about 0.17 s |
| A touch on a mood until the hub's answer | about 30 ms |
| A frame while a lamp is dragged | 4 ms, of which 1 ms paints the lamp and its glow |
| Drawing at rest | only when something changes |
| History of 14 readings that change every 10 s, a year | 76 MB, and 3 MB for the present day until midnight |
| History of 252 such readings, a year | 720 MB, and 52 MB for the present day |
| A chart of 14 readings | 4 to 19 ms |
| A chart of 252 readings | 50 to 130 ms, and 0.4 s for the power of all plugs today |
| Packing a day, once each night | 0.3 s with 14 readings, 3.8 s with 252; the memory goes up to 26 MB or 130 MB for that time |

The browser part was measured with Chromium's own profiler, driven as in `nix/checks/app.py`.
