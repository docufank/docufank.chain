// Package htlc implements a Hash Time-Locked Contract: funds are
// released when a preimage of the hash is revealed before the timeout,
// or refunded to the sender after the timeout.
package htlc