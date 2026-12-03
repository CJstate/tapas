//go:build !local

package gateway

// MountFrames lets the external tests mount the Frames endpoint over a
// broker of their own and an Authenticator that takes app tokens of any
// scope, which the gateway's own never does.
var MountFrames = mountFrames
