// Package contractaudit provides a hash-chained audit log for smart
// contract and script invocations. Each call is recorded with caller,
// function, arguments, result, gas used, and a hash that chains to
// the previous call.
package contractaudit
