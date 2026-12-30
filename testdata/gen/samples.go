package gen

// Samples has one file of each kind for the write command.
func Samples() map[string][]byte {
	return map[string][]byte{
		"photo.jpg":           SecretJPEG(6),
		"plain-photo.jpg":     PlainJPEG(),
		"image.png":           SecretPNG(),
		"image.gif":           SecretGIF(),
		"letter.docx":         SecretDOCX(),
		"plain-letter.docx":   PlainDOCX(),
		"kept-letter.docx":    KeptDOCX(),
		"changed-letter.docx": ChangedDOCX(),
	}
}
