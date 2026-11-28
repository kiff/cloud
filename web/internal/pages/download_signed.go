package pages

// WindowsSigned is whether Windows' published installer is signed
// (KIFF_WINDOWS_SIGNED=on). Off, Windows' download is offered as a public
// beta, with the release notes' unsigned line under it (UnsignedWindows):
// every desktop app may ship as a public beta, signed or not, with notes that
// say so. On, that line goes.
var WindowsSigned = false
