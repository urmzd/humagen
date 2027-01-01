# Native apps

Humagen has an app for iPhone, iPad and Mac, and one for Android. Each is a
client of the same API the console uses. Nothing is set on the server for them.

They are not in a store yet. Build them from this repository.

| App | Made with | Needs | Source |
|---|---|---|---|
| iPhone, iPad and Mac | Swift, SwiftUI | iOS 18 or macOS 15, Xcode 26 to build | `apps/apple` |
| Android | Kotlin, Jetpack Compose | Android 10, Android Studio to build | `apps/android` |

## What they do

| Place | What a person does there |
|---|---|
| Home | Starts a session, and opens what needs them |
| Sessions | Opens an earlier session |
| A session | Reads an answer as it is said, replies, stops, retries, and approves or answers what an agent asks |
| Alerts | Opens what an alert is about, and marks it done |

Everything else, such as agents, automations and settings, is in the console.
**Open in Browser** in a session's menu goes there.

## What each system adds

| | iPhone and iPad | Mac | Android |
|---|---|---|---|
| Ask from outside the app | Siri, Shortcuts, Spotlight, the Action button | The menu bar, Shortcuts | Share to Humagen, the icon's shortcuts |
| Files | Photos, Files, drag and drop | Files, drag and drop | Photos, files, anything shared |
| Told what needs them | A notification and the icon's number | The same, and a number in the menu bar | A notification |
| The token is kept in | The keychain | The keychain | Encrypted by a key in the Android Keystore |
| Links | `humagen://` | `humagen://` | `humagen://` |

A link opens a place: `humagen://session/<id>`, `humagen://alerts`, or
`humagen://new?text=...`, which fills the box and sends nothing.

## Connect

1. Type the address you open Humagen at, for example `humagen.example.com`.
2. Press **Sign In**. Your browser opens the server's own sign-in.
3. Press **Continue** there. The app opens again, signed in.

An address without `https` is refused, except for a server on the same device.
Against a server with [development sign-in](develop.md) there is no second step.

| The app says | Do this |
|---|---|
| Update your Humagen server first | Update the server. It is from before the apps, and cannot return a sign-in to one |
| A proxy signs people in to this server | Use the console. Behind Tailscale or Identity-Aware Proxy the API takes no token |

How the sign-in is protected is in
[Security](../architecture/security.md#sign-in-from-an-app).

## Run them from source

Build the server, and start it with a model that answers from a file. No model
key is needed.

```sh
make build
node scripts/native/serve.mjs            # http://127.0.0.1:8181, nobody signs in
PORT=8191 node scripts/native/serve.mjs --sign-in
```

- **iPhone, iPad and Mac:** open `apps/apple/Humagen.xcodeproj`, choose a
  simulator or My Mac, and run. Connect to `127.0.0.1:8181`.
- **Android:** open `apps/android` in Android Studio, choose an emulator, and
  run. Connect to `10.0.2.2:8181`, which is how an emulator reaches its computer.

Test the clients, which need no simulator and no Android SDK:

```sh
HUMAGEN_URL=http://127.0.0.1:8181 swift test --package-path apps/apple/HumagenKit
HUMAGEN_URL=http://127.0.0.1:8181 gradle -p apps/android :core:test
```

Without `HUMAGEN_URL` the tests that need a server are left out.

Take pictures of the screens, in light and in dark:

```sh
scripts/native/capture-phone.sh <Humagen.app> <folder>     # a booted simulator
scripts/native/capture-mac.sh <Humagen.app> <folder>
scripts/native/android-journey.sh <folder>                 # an emulator; it uses the app too
```

The `Native apps` workflow does all of this for a pull request that touches the
apps or the API, and keeps the pictures.

## How they are built

```text
apps/apple
  HumagenKit            the client, the transcript and the words, no interface
  Humagen               one SwiftUI app for iPhone, iPad and Mac
apps/android
  core                  the same as HumagenKit, in Kotlin
  app                   the Compose app
testdata/native         what a server answered, which both are tested against
```

- Each app reads the API with small types of its own. `testdata/native` holds
  recorded answers, and `TestNativeFixturesMatchTheSpec` holds those to
  `api/openapi.yaml`. Record them again with `node scripts/native/record.mjs`.
- The agents' characters come from the console's drawing
  (`scripts/native/marks.tsx`).
- The apps follow the console's words and [UI standards](../reference/ui-standards.md).
  Type, menus and navigation are the system's own.

## Not built yet

| What | Why it waits |
|---|---|
| Push from Apple and Google | It needs a signed app, and a sender on the server. Today the apps read updates themselves: while open, for about 30 seconds after you leave them, and then when the system gives them a turn, about every 15 minutes at best |
| A share extension, widgets and Live Activities on iPhone | They read the token from a shared keychain group, which needs a signing team |
| Store releases and updates | They need signing |
| A longer sign-in | A sign-in ends after 8 hours without use and 24 hours in all, as `humagenctl`'s does. That is short for a phone |
