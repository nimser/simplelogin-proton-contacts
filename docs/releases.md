# Releases

Three artifacts share this repository and one HTTP contract, so they share a
history. They do not share a version.

| Artifact  | Tag           | Channel                                    |
| --------- | ------------- | ------------------------------------------ |
| Go core   | `v0.1.0`      | source, `go build ./cmd/slpc`              |
| Android   | `android/v*`  | signed APK on Releases, F-Droid later      |
| Extension | `ext/v*`      | Chrome Web Store, AMO                      |

The Go module sits at the repository root, so its tags stay unprefixed. The
clients take prefixes.

**No Google Play.** Signed APKs on Releases, and F-Droid if it ever earns an
audience beyond its author.

F-Droid builds from a subdirectory with `subdir: android/app` in the fdroiddata
metadata. `UpdateCheckMode: Tags` reads the version code out of the Gradle file
at each tag, so a core-only tag reports an unchanged Android version and cannot
trigger a spurious app release.

Installs from different channels carry different signatures and cannot upgrade
into each other. Pick one per device.

The extension ships unbundled: no build step, so AMO requires no source
submission and the shipped code is the reviewed code.
