# Workngn Next for macOS

This local preview opens the personal workspace in a native window. Use it to keep projects, conversations, tickets and agent profiles on one Mac. Assigning work to an agent does not make a provider request. Git checkout review and provider sign-in remain separate command-line workflows.

## Build locally

Use a trusted source tree with the personal workspace and the server's `-desktop` option. Build on macOS 13 or later with the Xcode command line tools and Go 1.27 installed. Run from the repository root.

```sh
out=$(mktemp -d)
desktop/macos/build.sh "$out"
open "$out/Workngn Next.app"
```

Choose a local output folder outside iCloud Drive and other synchronized locations. File Provider can add Finder metadata after signing, including in synced Desktop and Documents folders. That metadata can break strict signature verification. If this happens, build again in a fresh local folder as above. Verify the app after moving it.

```sh
codesign --verify --deep --strict "$out/Workngn Next.app"
```

The script builds for this Mac's architecture and refuses to overwrite an existing app. It signs the helper and the bundle ad hoc for local development. This preview has no Developer ID signature, notarization or automatic updates. Keep it local. A build failure may leave an incomplete bundle. Choose a fresh output directory for the next build.

## Use the app

Double-click **Workngn Next**. No account, terminal, development tools, Git checkout or internet connection is required at runtime. Open a project, post a message and create a ticket from it. Use **Agents** to set up a local profile. Quit with Command-Q or close the window.

The app shares `~/Library/Application Support/workngn-next/personal` with the personal workspace server. Stop other copies before opening the app. If another copy owns the folder, close it and select **Try again**. The app keeps the data folder when you quit or replace the bundle. Back up the folder with the app closed before changing builds.

Each launch starts the bundled helper on a fresh loopback port and obtains its address through a private pipe. WKWebView uses an ephemeral browser store. Main-frame navigation is limited to that local root and its fragment routes. Closing the app closes the server's input pipe, including when the parent process crashes. This is a single-user workspace. Local processes running as your user are trusted.

## Run the macOS CI checks locally

```sh
desktop/macos/test.sh --headless
```

The macOS job runs this check on pull requests and pushes to main. It tests URL and launch message handling, builds the native app, verifies the ad hoc signatures with strict checking and compiles the WebKit test entry point. It starts the packaged helper with disposable data and an empty tool path to check the workspace page and API, lock conflicts and shutdown when the input pipe closes.

## Test the packaged app in a desktop session

```sh
desktop/macos/test.sh
```

Run this in a signed-in macOS desktop session. The tests check launch messages and URL restrictions, build and verify the app, then compile a separate test entry point and bundle identifier with disposable data. The invisible test window opens the real embedded page, saves a sample project, checks route restrictions, quits and reopens. The test also checks a busy workspace, retries after lock release and kills the test app before reopening the saved project. A `Killed: 9` diagnostic at the simulated crash is expected. The final line should be `Passed recover`.
