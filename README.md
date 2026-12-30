<p align="center">
  <img src="assets/logo.png" alt="Empty Pockets logo" width="160">
</p>

<h1 align="center">Empty Pockets</h1>

<p align="center">
  See the hidden data in your photos and documents.<br>
  Then save a clean copy before you send them.
</p>

<p align="center">
  <img alt="License: MIT" src="https://img.shields.io/badge/license-MIT-blue.svg">
  <img alt="Platforms" src="https://img.shields.io/badge/platform-Windows%20%7C%20Linux-lightgrey.svg">
  <img alt="Status: in development" src="https://img.shields.io/badge/status-in%20development-orange.svg">
</p>

<p align="center">
  <a href="https://discord.gg/VU8RUByEeG">Discord</a> ·
  <a href="docs/project-plan.md">Project plan</a> ·
  <a href="docs/add-a-format.md">Add a format</a> ·
  <a href="CONTRIBUTING.md">Contributing</a>
</p>

---

## Why

A photo can contain the GPS position of your home. A Word document can contain your name, your comments and the text that you deleted. You do not see this data, but every person who gets the file can read it.

You empty your pockets before you wash your clothes. Empty Pockets does the same for a file before you send it.

## Features

- **Show.** Lists the hidden data in plain words, for example: "This photo contains the GPS position of the place where you took it."
- **Empty.** Saves a clean copy next to the original. The original does not change.
- **Check.** Returns exit code 1 when a file leaks data, for CI and Git hooks.
- **Same picture.** JPEG and PNG pixels are identical before and after.
- **Second look.** The tool inspects each clean copy again and deletes it if hidden data is still there.
- **Web page.** A local page for people who do not use a terminal.
- **Local only.** One Go binary with no other dependencies. No account, no upload, no telemetry.

| Format | What Empty Pockets finds and removes |
| --- | --- |
| JPEG | GPS, names, camera, serial numbers, dates, thumbnails, comments, editor data, data after the picture |
| PNG | Text chunks, EXIF, XMP, dates, data after the picture |
| GIF | Comments, XMP, app extensions, plain text extensions, extra loop/GCE data, data after the picture |
| DOCX | Author, company, comments, tracked changes, edit times, template path, unused images and notes, and the hidden data in its images |

MP3, WebP, XLSX, PPTX and MP4 are open issues. [You can add one](docs/add-a-format.md).

## How it works

```mermaid
flowchart LR
    A[Your file] --> B[Detect<br/>which format is it?]
    B --> C[Inspect<br/>list the hidden data]
    C --> D[Clean<br/>copy only the safe parts]
    D --> E[Verify<br/>inspect the copy again]
    E -- nothing left --> F[photo.clean.jpg]
    E -- something left --> G[Delete the copy<br/>and show an error]
```

[`docs/how-it-works.md`](docs/how-it-works.md) explains the code in small steps.

## Install

There is no release yet. Build it from source with [Go](https://go.dev/dl/) 1.27 or later and Git.

Windows (PowerShell):

```powershell
git clone https://github.com/The-Pulse-Engine/Empty-Pockets.git
cd Empty-Pockets
go build -o pockets.exe ./cmd/pockets
.\pockets.exe --version
```

Linux:

```sh
git clone https://github.com/The-Pulse-Engine/Empty-Pockets.git
cd Empty-Pockets
go build -o pockets ./cmd/pockets
./pockets --version
```

To type only `pockets`, move the program to a folder on your `PATH`. The examples below assume that you did this.

## Quick start

Make a folder with test files. They contain invented hidden data:

```sh
go run ./testdata/gen/write samples
```

See what a photo reveals:

```sh
pockets show samples/photo.jpg
```

```text
samples/photo.jpg (JPEG)
  [high] This photo contains the GPS position of the place where you took it.
      19.2183, 72.9781
      jpeg.exif.gps, APP1 segment, offset 49
  ...
  [stays] This photo stores how a viewer must turn it. Without it, the photo turns on its side. (6)
```

Save a clean copy:

```sh
pockets empty samples/photo.jpg
```

Or open the web page:

```sh
pockets open
```

## Commands

| Command | Flags | Description |
| --- | --- | --- |
| `pockets show <path>...` | `--json` | Print what the files reveal |
| `pockets empty <path>...` | `--in-place`, `--accept-changes`, `--reject-changes` | Save `photo.clean.jpg` next to `photo.jpg` |
| `pockets check <path>...` | none | Return exit code 1 if a file leaks data. It never prints the private values. |
| `pockets open` | `--port N`, `--no-browser` | Start the web page in your browser |
| `pockets formats` | none | List the supported formats |

A path can be a file or a folder. `pockets --version` prints the version.

| Exit code | Meaning |
| --- | --- |
| 0 | Everything is fine |
| 1 | A file leaks data (`check`), or the tool could not read or clean a file |
| 2 | The command has a mistake |

**Tracked changes.** A Word document with tracked changes contains two versions of its text. The tool does not guess. Use `--accept-changes` or `--reject-changes`.

**Files that it refuses.** Some files cannot be cleaned safely. Examples are signed, encrypted or damaged files, documents with macros, and documents with charts, embedded files or images in an unsupported format. You then get an error and no clean copy.

## What it does not do

- It does not hide what people can see, such as a face, a street sign or a name in the text.
- It does not remove watermarks or the pattern of a camera sensor.
- It does not change the file name. `Offer letter Asha Rao.docx` still has a name in it.
- It does not edit metadata, and it does not upload anything.

Read [`docs/threat-model.md`](docs/threat-model.md) for the exact limits. To report a vulnerability, read [`SECURITY.md`](SECURITY.md).

## Platform notes

Windows and Linux are supported. The tests also run on macOS, but macOS is experimental and has no release file.

## Contributing

There are open issues for each level: [easy](https://github.com/The-Pulse-Engine/Empty-Pockets/issues?q=is%3Aopen+label%3Aeasy), [medium](https://github.com/The-Pulse-Engine/Empty-Pockets/issues?q=is%3Aopen+label%3Amedium) and [hard](https://github.com/The-Pulse-Engine/Empty-Pockets/issues?q=is%3Aopen+label%3Ahard). Read [`CONTRIBUTING.md`](CONTRIBUTING.md) for the setup, and [`docs/add-a-format.md`](docs/add-a-format.md) for a new format. To claim an issue or ask a question, comment on it or join the [PulseEngine Discord](https://discord.gg/VU8RUByEeG).

## License

[MIT](LICENSE) © 2026 PulseEngine
