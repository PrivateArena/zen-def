// Package mimeapps owns the default-application registry as a document: the
// byte-exact mimeapps.list parser, the layered merge, the change plan, the
// unified preview, and the atomic apply.
//
// Contract (plan §5.4): "no unnecessary change to the file" — setting one
// default rewrites one line and keeps every comment, blank line, unknown
// group and the file mode. This package contains the module's only disk
// mutation (apply.go), enforced by make single-writer-gate.
package mimeapps
