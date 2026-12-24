// Package protocol defines the strongly typed wire protocol shared between
// the Oasis control-plane server and the Linux oasis-agent binary.
//
// Dependency rule: this package must only import the Go standard library
// and must never depend on any internal/ package.
package protocol

// ProtocolVersion is the current Oasis server <-> agent wire protocol version.
const ProtocolVersion = 1
