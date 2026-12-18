package receipt_test

import (
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/ethclient/simulated"
)

// openChain is an in-process chain for one test, never closed: the test
// binary's exit ends it. Closing it races a goroutine the backend starts
// (eth/downloader's event loop): if Close runs before that goroutine has
// subscribed, its subscription is nil and its deferred Unsubscribe panics,
// taking every test in the package down with it.
func openChain(alloc types.GenesisAlloc) *simulated.Backend {
	return simulated.NewBackend(alloc)
}
