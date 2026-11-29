// Package ui is the Gio front end: the Types tab, the Applications tab, the
// register-a-portable-binary wizard, the preview pane and the status line.
//
// Contract (plan §5.5): no decisions here. All state lives in model.go as
// plain data; every user action returns a mimeapps.Plan that the UI renders
// verbatim before anything is written.
package ui
