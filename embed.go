package cleanpulse

import "embed"

// UIFS embeds all static frontend assets under ui/.
//
//go:embed all:ui
var UIFS embed.FS

// IconICO embeds the application icon.
//
//go:embed assets/icon.ico
var IconICO []byte
