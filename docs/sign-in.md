# Sign-in

Hearth signs in to Google and Spotify as an application of your own, so no one else stands between you and them. Hearth must
already have its HTTPS address, here `https://hearth.example.ts.net`.

## Google: calendar and tasks

1. In the [Google Cloud console](https://console.cloud.google.com), make a project and enable the **Google Calendar API** and the
   **Google Tasks API**.
2. Under **Google Auth Platform**, fill in the consent screen with the audience **External**, then **publish** the app. It needs no
   verification for yourself; Google shows a warning that you can pass. While an app is in testing, Google ends every
   sign-in after 7 days.
3. Make a client of the type **Web application** with the redirect address
   `https://hearth.example.ts.net/login/google/callback`.
4. The client id goes to `[accounts]` in the config, the client secret to `[accounts]` in the secrets file.

## Spotify

1. In the [developer dashboard](https://developer.spotify.com/dashboard), make an app with the **Web API** and the redirect
   address `https://hearth.example.ts.net/login/spotify/callback`.
2. The client id goes to `[accounts]` in the config. It needs no secret.

Playing, pausing and skipping need Spotify Premium.

## Sign in

Restart Hearth, open the app and touch the yellow band, or open the page Accounts. A Spotify sign-in lasts six months; Hearth
reminds you before it ends.

Hearth asks for: reading your calendars and events, reading and changing your tasks, and reading and controlling what plays.
