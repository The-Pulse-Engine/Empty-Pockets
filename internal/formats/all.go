// Package formats lists every file format that Empty Pockets can clean.
package formats

import (
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats/docx"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats/gif"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats/jpeg"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/formats/png"
	"github.com/The-Pulse-Engine/Empty-Pockets/internal/handler"
)

// All has one line for each format.
var All = []handler.Handler{
	jpeg.Handler{},
	png.Handler{},
	docx.Handler{},
	gif.Handler{},
}
