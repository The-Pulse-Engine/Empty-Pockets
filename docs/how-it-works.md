# How Empty Pockets works

This page goes through the code in small steps. You do not need to know Go to follow it. After you read it, you can explain the project to another person.

## The idea in one minute

A photo is not only a picture. The file also has small labels: where you took the photo, when, and with which camera. A Word document has labels too, such as your name.

Empty Pockets copies the file piece by piece. It copies a piece only if it is on a list of safe pieces. It leaves out everything else. Then it reads its own copy again. If it still finds a label, it throws the copy away and tells you.

Think of a guard at a door with a guest list. A guard with a list of bad people lets in every new bad person. A guard with a guest list stops everybody who is not on it. Empty Pockets uses the guest list.

## The path of one photo

You type `pockets empty photo.jpg`. This happens:

| Step | What happens | Where |
| --- | --- | --- |
| 1 | The program reads your command and finds the word `empty`. | `cmd/pockets/main.go`, function `cli` |
| 2 | It makes a list of files. For a folder, it finds each file inside. | `internal/engine/run.go`, function `Files` |
| 3 | It starts workers, one for each processor core. Each worker takes the next file. | `internal/engine/run.go`, function `Run` |
| 4 | It asks each format: "Is this yours?" JPEG says yes, because the file starts with the bytes `FF D8 FF`. | `internal/engine/engine.go`, function `detect` |
| 5 | JPEG lists the hidden data. | `internal/formats/jpeg/jpeg.go`, function `Inspect` |
| 6 | JPEG writes the safe pieces to a temporary file. | the same file, function `Clean` |
| 7 | The engine inspects the temporary file. Is anything left? Then it deletes the file and stops with an error. | `internal/engine/engine.go`, function `cleanToTemp` |
| 8 | The temporary file gets the name `photo.clean.jpg`. | the same file, function `publish` |

`pockets show` stops after step 5 and prints the list. `pockets check` does the same but prints no private values.

## The parts of the code

### The engine: `internal/engine`

The engine is the manager. It opens files, writes files and decides if a copy is good. It knows nothing about photos or documents.

Three details are important:

- **A temporary file first.** The copy gets its real name only when it is complete and checked. If the power goes off in the middle, you never have a half file with a good name.
- **It takes the name before it renames.** A rename can overwrite another file. So the engine first creates an empty file with the final name, in a mode that fails when the name is in use.
- **A crash in one format stops only one file.** The function `recoverTo` turns a crash into an error message.

### The contract: `internal/handler`

This small file says what a format must do: `Detect`, `Inspect` and `Clean`. Because of this contract, a new person can add a format and never touch the engine.

It also has the kinds of errors. "Damaged" means that the file is broken. "Refused" means that the file is fine, but the tool cannot clean it safely.

### The report: `internal/finding` and `internal/messages`

A `Finding` is one line in the report. It has an ID such as `jpeg.exif.gps`, a risk, the value and the place in the file.

The sentence that you read is not in the Go code. It is in `internal/messages/en.json`. A translator can change it without knowing Go.

The function `Clip` makes a value safe to print. A comment in a photo can contain special characters that change your terminal. `Clip` replaces them with `?`.

### JPEG: `internal/formats/jpeg`

A JPEG file is a row of boxes. Each box starts with `FF`, then one byte that says what is in the box, then the length.

The function `run` opens the boxes one after the other:

- A box that a viewer needs, such as a colour table: copy it.
- The box with the picture: copy it byte for byte. The tool never decodes the picture, so the pixels cannot change.
- Any other box, such as EXIF or a comment: write a line in the report and do not copy it.

There is one exception. Many phones store the photo on its side and add a note: "turn it". If the tool drops this note, the photo is on its side. So the tool writes a new, tiny EXIF box that has only this note.

`Inspect` and `Clean` are the same function. For `Inspect`, the copy goes nowhere. So the report and the clean copy can never disagree.

### PNG: `internal/formats/png`

PNG works in the same way. The boxes have names of four letters, such as `IDAT` for the picture and `tEXt` for a text. Each box has a checksum, which is a number that shows if the data is damaged. The tool compares it.

### GIF: `internal/formats/gif`

A GIF file starts with a header and a screen description, then a row of image blocks and extension blocks. The tool copies each image block byte for byte. It keeps only the normal graphic control block and the loop sub-block of `NETSCAPE2.0` / `ANIMEXTS1.0` so animation still plays, and drops comments, plain text extensions, XMP (including its 258-byte magic trailer), other app extensions, and any extra sub-blocks.

### EXIF and XMP: `internal/exif` and `internal/xmp`

EXIF is the block with the camera data. It is a table: a number for the kind of data, and a place where the value is. The code reads the table and sorts each entry into a group, such as "GPS" or "owner".

A bad file can say "the value is at position 4,000,000,000". The code compares each position with the size of the block before it reads.

XMP is a second kind of label that photo editors write. It is XML text.

### DOCX: `internal/formats/docx`

A DOCX file is a ZIP file. Inside are XML files and images. This is the largest part of the project. It has four files:

| File | What it does |
| --- | --- |
| `docx.go` | Follows the links between the parts |
| `scrub.go` | Cleans the XML |
| `xml.go` | Reads XML and writes it back |
| `report.go` | Collects the findings |

**Following the links.** The parts of a document have links, like web pages. The main text links to the images, the comments and the settings. `docx.go` starts at the main text and follows each link. A part that no link leads to is never copied. If the text shows something that the tool does not know, such as a chart, it refuses the file.

**Cleaning the XML.** `scrub.go` looks at one paragraph or table at a time. It removes comment marks, edit session numbers and the names of the original picture files.

Here, the guest list has a limit. The tool has a guest list for the parts of the document and for its settings. But inside the text, Word uses many hundreds of tags, and the text breaks if one is missing. So inside the text, the tool has a list of tags to remove or report, and it copies the other tags that belong to Office. Tags from other programs go.

**Tracked changes.** Word stores deleted text inside a `del` tag and new text inside an `ins` tag. "Accept" keeps the `ins` text and drops the `del` text. "Reject" does the opposite. When somebody deletes the end of a paragraph, two paragraphs become one. The small type `joiner` does this.

**Writing XML back.** Go can read XML, but it changes the names when it writes. Word then says that the file is damaged. So `xml.go` keeps the original bytes of each tag and writes those bytes.

**Images inside the document.** The DOCX code gives each image back to the engine. The engine finds JPEG or PNG and cleans it. So a photo in a document gets the same treatment as a photo in a folder.

### ZIP files: `internal/zipx`

A small ZIP file can unpack to a huge amount of data. People call this a ZIP bomb. `zipx` counts each byte that it unpacks and stops at a limit. It also writes ZIP files without dates.

### The web page: `internal/ui` and `web`

`pockets open` starts a small web server on your own computer and opens the browser. The page sends your file to this server, and the server calls the engine. Nothing goes to the internet.

Any website that you visit could try to talk to this server. The function `guard` stops that with three questions:

1. Is the address `127.0.0.1` or `localhost`? A trick called DNS rebinding uses a different name.
2. Does the request have the secret token? It is a random text that only your page knows. It changes each time.
3. Does the request come from our page?

### The test files: `testdata/gen`

This code makes photos and documents with invented hidden data. Each secret has the word `CANARY` in it. A test cleans the file and then searches for this word. If the word is there, the test fails.

## Questions that people ask

**Why not use an image library to save the photo again?** That changes the pixels and lowers the quality. It also does not remove everything in all cases.

**How do you know that it works?** The tool checks its own copy, and the tests search for the word `CANARY`. The tests also compare each pixel. For DOCX, we made documents in Microsoft Word, cleaned them and opened them in Word again.

**What if there is a kind of hidden data that you do not know?** The tool copies only safe parts, so it leaves out the unknown part. The report says "data that Empty Pockets does not know".

**Can it be 100% sure?** No tool can. [`threat-model.md`](threat-model.md) lists the limits.

**Why Go?** You get one program file with no installation, and it is fast. The project uses only the standard library of Go.
