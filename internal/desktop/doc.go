// Package desktop catalogs .desktop entries and renders the bytes of the
// artifacts an app registration needs: the entry itself, the user
// mimeinfo.cache, and an Xfce helper file.
//
// Contract (plan §5.3): this package produces bytes and never touches the
// disk — internal/mimeapps/apply.go is the module's only writer.
package desktop
