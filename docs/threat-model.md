# Threat model

This page says what Empty Pockets protects, how each promise is tested, and what the tool cannot do.

## What it protects

You want to send a file, and you do not want to send private data that you cannot see. The person who gets the file can use any tool to read it. After `pockets empty`, the hidden data must not be in the file.

The files that you clean can come from other people. So the tool also protects your computer from a file that somebody made to attack it.

## Safety rules and tests

| # | Rule | What it stops | Tests |
| --- | --- | --- | --- |
| 1 | A handler copies only the parts that it knows are safe. It drops unknown parts and reports them. | New or rare kinds of metadata that nobody thought of | `TestCleanRemovesEverySecretAndKeepsPixels` in `jpeg_test.go` and `png_test.go`, `TestCleanRemovesEverySecret` and `TestLooseTextGoes` in `docx_test.go` |
| 2 | The engine inspects each clean copy again. If hidden data is left, it deletes the copy and returns an error. | A mistake in a handler | `TestVerifyDeletesABadCopy` in `engine_test.go` |
| 3 | The original stays. The tool never overwrites a file without `--in-place`. | Loss of the original | `TestEmptyKeepsTheOriginal`, `TestEmptyNeverOverwrites`, `TestInPlaceKeepsTheOriginalAfterAnError` in `engine_test.go` |
| 4 | JPEG and PNG pixels are identical before and after. | Loss of quality | `TestCleanRemovesEverySecretAndKeepsPixels` in `jpeg_test.go` and `png_test.go` |
| 5 | The report lists each kept item and the reason. | A false feeling of safety | `TestEveryFindingHasAText` in `engine_test.go`, `TestKeptItemsAreReported` in `docx_test.go` |
| 6 | Encrypted, signed and damaged files give an error and no output file. | A file that only looks clean | `TestDamagedFiles` in `jpeg_test.go`, `TestBadFiles` in `png_test.go`, `TestRefusedFiles` and `TestDamagedAndLargeFilesAreStillWordFiles` in `docx_test.go`, `TestCutFiles` in `engine_test.go` |
| 7 | ZIP files have limits for the unpacked size, the file count and the nesting depth. | ZIP bombs | `TestLimits` in `docx_test.go`, `TestPackedTextHasALimit` in `png_test.go` |
| 8 | The web page listens only on `127.0.0.1`. It checks the `Host` header, the `Origin` header and a session token. | Websites and other devices that try to use the page | `TestSecurityChecks` in `ui_test.go` |
| 9 | Errors show the finding ID and the offset, and never the value. `pockets check` prints no values. | Private data in logs | `TestVerifyDeletesABadCopy` in `engine_test.go`, `TestShowEmptyCheck` in `main_test.go` |
| 10 | Code makes every test file. | Private files in the repository | `TestOnlyGeneratedTestFiles` in `engine_test.go` |

Each secret in a test file contains the word `CANARY`. The tests search the clean copy for this word. This is important, because the verify step uses the same code as the report. If that code does not know a hiding place, the verify step does not know it either. The word search finds such a mistake.

## Default limits

| Limit | Value |
| --- | --- |
| Unpacked size of one DOCX | 1 GB |
| Entries in one DOCX | 10,000 |
| Files inside files | 3 levels |
| One image inside a DOCX | 32 MB |
| One paragraph or table in a DOCX | 16 MB of XML |
| One upload to the web page | 4 GB |

## What stays in the file

The tool keeps these items and tells you about them:

- The orientation of a photo. Without it, the photo turns on its side.
- The colour profile. It can contain the name of the profile or of a screen.
- In a document: text that is formatted as hidden, descriptions of pictures, links to local files, data from add-ins such as citation managers, and the names of bookmarks and form fields. They are a part of the document, so you decide.

## Known limits

- **Visible data.** A face, a street sign or your name in the text stays.
- **The picture itself.** Watermarks and the pattern of the camera sensor stay. Both can link a picture to a person or a camera.
- **Needed tables.** The tool copies the tables that a decoder needs, such as colour tables, without a check of their meaning. A person can hide a small message in them on purpose.
- **The file name.** It stays the same, plus `.clean`.
- **Tags inside a Word text.** The list of safe parts covers the parts of a DOCX, its settings and the data of other programs. Inside the text, Word has many hundreds of tags. There, the tool removes or reports the tags that are known to hold private data and copies the other Office tags. A new kind of Office tag can stay without a report.
- **Space between ZIP entries.** The clean step drops data that sits between the entries of a DOCX, but `show` and `check` do not report it.
- **XML names.** A document can declare the name of another program in its first tag. The data of that program goes, but the declaration stays.
- **The old file.** The original still has all its data. If you delete it, it can stay in the recycle bin, in a backup or on the disk.
- **Temporary files.** The web page stores your file in a temporary folder that only your user account can read. The tool deletes it after each request. After a crash or a power failure, a copy can stay there. Look for a folder with a name that starts with `pockets-`. The command line writes a file with a name such as `.pockets-123.tmp` next to the original.
- **Other programs of your user account.** They can read your files without this tool. They can also read the session token of the web page while the browser starts.

## Out of scope

- An administrator of your computer, or malware on it
- Attacks that need your unlocked computer
- Mistakes in the browser or in the operating system

To report a problem with a rule on this page, read [`SECURITY.md`](../SECURITY.md).
