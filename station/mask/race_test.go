//go:build race

package mask

// streamBytes is how much text the bound test streams: the race detector makes each byte several times dearer, so a build with it
// streams a tenth as much. The bound does not depend on the length.
const streamBytes = 10 << 20
