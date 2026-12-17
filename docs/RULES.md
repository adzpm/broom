# Rules

**System junk**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `user-caches` | safe | for good | Per-application caches in ~/Library/Caches. Applications rebuild them when needed. |
| `user-logs` | safe | for good | Log files applications wrote to ~/Library/Logs. |
| `crash-reports` | safe | for good | Reports written when an application crashed or hung. Useful only while investigating that crash. |
| `trash` | caution | for good | Everything in the Trash of your home volume. |

**Browsers**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `safari-cache` | safe | for good | Copies of pages, images and scripts Safari keeps to load sites faster. |
| `chrome-cache` | safe | for good | Copies of pages, images and scripts Chrome keeps to load sites faster. |
| `chrome-history` | caution | for good | The list of pages visited in every Chrome profile. |
| `chrome-cookies` | caution | for good | Cookies of every Chrome profile. |
| `chrome-sessions` | caution | for good | Open windows and tabs Chrome saved to restore them. |
| `edge-cache` | safe | for good | Copies of pages, images and scripts Edge keeps to load sites faster. |
| `edge-history` | caution | for good | The list of pages visited in every Edge profile. |
| `edge-cookies` | caution | for good | Cookies of every Edge profile. |
| `edge-sessions` | caution | for good | Open windows and tabs Edge saved to restore them. |
| `brave-cache` | safe | for good | Copies of pages, images and scripts Brave keeps to load sites faster. |
| `brave-history` | caution | for good | The list of pages visited in every Brave profile. |
| `brave-cookies` | caution | for good | Cookies of every Brave profile. |
| `brave-sessions` | caution | for good | Open windows and tabs Brave saved to restore them. |
| `arc-cache` | safe | for good | Copies of pages, images and scripts Arc keeps to load sites faster. |
| `arc-history` | caution | for good | The list of pages visited in every Arc profile. |
| `arc-cookies` | caution | for good | Cookies of every Arc profile. |
| `arc-sessions` | caution | for good | Open windows and tabs Arc saved to restore them. |
| `vivaldi-cache` | safe | for good | Copies of pages, images and scripts Vivaldi keeps to load sites faster. |
| `vivaldi-history` | caution | for good | The list of pages visited in every Vivaldi profile. |
| `vivaldi-cookies` | caution | for good | Cookies of every Vivaldi profile. |
| `vivaldi-sessions` | caution | for good | Open windows and tabs Vivaldi saved to restore them. |
| `chromium-cache` | safe | for good | Copies of pages, images and scripts Chromium keeps to load sites faster. |
| `chromium-history` | caution | for good | The list of pages visited in every Chromium profile. |
| `chromium-cookies` | caution | for good | Cookies of every Chromium profile. |
| `chromium-sessions` | caution | for good | Open windows and tabs Chromium saved to restore them. |
| `firefox-cache` | safe | for good | Copies of pages, images and scripts Firefox keeps to load sites faster. |
| `firefox-cookies` | caution | for good | Cookies of every Firefox profile. |
| `firefox-sessions` | caution | for good | Open windows and tabs Firefox saved to restore them. |

**Developer**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `xcode-derived-data` | safe | for good | Build products, indexes and logs of Xcode projects. The next build recreates them. |
| `xcode-device-support` | safe | for good | Debug symbols copied from connected devices. Xcode copies them again when a device connects. |
| `xcode-archives` | caution | to Trash | Archived builds of your applications, kept by the Xcode Organizer. |
| `simulator-caches` | safe | for good | Caches of the iOS Simulator runtimes. |
| `homebrew-cache` | safe | for good | Downloaded bottles and source archives. Homebrew downloads them again when needed. |
| `npm-cache` | safe | for good | Downloaded packages, npx installs and npm logs. npm downloads packages again when needed. |
| `pnpm-cache` | safe | for good | Package metadata cached by pnpm. pnpm fetches it again when needed. |
| `pip-cache` | safe | for good | Wheels and downloads cached by pip. pip downloads them again when needed. |
| `go-build-cache` | safe | for good | Compiled packages and test results. The next build recompiles what it needs. |
| `go-module-cache` | caution | for good | Source code of every Go module downloaded so far. |
| `gradle-cache` | safe | for good | Downloaded dependencies and build caches of Gradle. Gradle fetches and rebuilds them when needed. |
| `maven-repository` | caution | to Trash | Artifacts Maven downloaded or installed into ~/.m2/repository. |
| `cocoapods-cache` | safe | for good | Downloaded pods. CocoaPods downloads them again on the next install. |
| `cargo-registry-cache` | safe | for good | Downloaded crate archives and their unpacked sources. Cargo downloads and unpacks them again when needed. |
| `jetbrains-caches` | safe | for good | The index and tmp folders of JetBrains IDEs: search indexes and temporary files. An IDE builds its indexes again on the next start, which takes a while. Nothing else of the IDE is touched: its file system cache and Local History stay. |
| `jetbrains-logs` | safe | for good | Log files of JetBrains IDEs. |
| `android-studio-caches` | safe | for good | The index and tmp folders of Android Studio: search indexes and temporary files. It builds its indexes again on the next start, which takes a while. Nothing else of the IDE is touched: its file system cache and Local History stay. |

**Other**

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `ios-backups` | caution | to Trash | Backups of iPhone and iPad made by Finder on this Mac. |

**Duplicates** (`--module dupes`)

| Rule | Risk | Goes | What it removes |
|---|---|---|---|
| `dupes-files` | caution | to Trash | Files with exactly the same content as another file, which stays where it is. |

Rules over data that regenerates remove it permanently. The three rules
over data that does not come back (`xcode-archives`, `maven-repository`,
`ios-backups`) move it to the Trash.

In `~/Library/Caches` broom preselects only folders named like an
application's bundle identifier (`com.example.app`). Other folders are
listed with `check first` and left for you to decide; a few that are known
not to be caches (Poetry's virtual environments, Deno's storage, browsers
installed by Playwright and Cypress) are never listed.
