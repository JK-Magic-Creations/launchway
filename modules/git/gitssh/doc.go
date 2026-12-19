// Package gitssh is the secure shell door of the Git transport: a listener that lets a person with a registered public key run the two
// Git services, git-upload-pack and git-receive-pack, on the repositories they may reach, and nothing else. It checks the key, the
// command and the limits of the connection; who the key's person is in an Organization, what the person may do there, and the
// transfer itself are the application's (Handler), which is the same decision and the same Git the smart HTTP door ends in.
//
// There is no shell, no terminal, no agent or port forwarding, no subsystem and no environment but GIT_PROTOCOL, which only asks Git
// for a protocol version. The host key is a file that must exist and must not be readable by every user of the machine.
package gitssh
