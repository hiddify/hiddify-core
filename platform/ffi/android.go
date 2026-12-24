//go:build android

package ffi

import "github.com/sagernet/sing-box/experimental/libbox"

// FindConnectionOwnerUid finds the uid of the app that owns a connection by reading /proc/net. It is
// for Android 7 to 9: Android 10 closed /proc/net to apps and brought getConnectionOwnerUid instead.
func FindConnectionOwnerUid(ipProtocol int32, sourceAddress string, sourcePort int32, destinationAddress string, destinationPort int32) (int32, error) {
	owner, err := libbox.FindConnectionOwner(ipProtocol, sourceAddress, sourcePort, destinationAddress, destinationPort)
	if err != nil {
		return 0, err
	}
	return owner.UserId, nil
}
