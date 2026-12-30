package utxo

import (
	"fmt"
	"math"
	"time"
)

// OfflineSigningAmounts is a read-only calculation derived from a request and
// an independently trusted UTXO view. It does not authorize or sign a transaction.
type OfflineSigningAmounts struct {
	InputTotal  int64
	OutputTotal int64
	Fee         int64
}

// ValidateOfflineSigningRequestAgainstUTXO authenticates every previous-output
// claim against the supplied UTXO set and calculates totals with overflow checks.
//
// SECURITY: callers must construct this UTXOSet from an independently trusted,
// validated chain state on the offline device. A UTXOSet copied from the same
// untrusted online request/source does not establish authenticity.
func ValidateOfflineSigningRequestAgainstUTXO(
	request OfflineSigningRequest,
	chainUTXOs *UTXOSet,
	now time.Time,
) (OfflineSigningAmounts, error) {
	var amounts OfflineSigningAmounts
	if err := request.ValidateStructure(now); err != nil {
		return amounts, err
	}
	if chainUTXOs == nil {
		return amounts, fmt.Errorf("trusted UTXO view is required")
	}

	claims := make(map[OutPoint]PreviousOutputClaim, len(request.Previous))
	for _, claim := range request.Previous {
		claims[claim.OutPoint] = claim
	}

	for index, input := range request.Transaction.Inputs {
		claim, ok := claims[input.PreviousOutPoint]
		if !ok {
			return OfflineSigningAmounts{}, fmt.Errorf("input %d has no previous-output claim", index)
		}
		actual, exists := chainUTXOs.Get(input.PreviousOutPoint)
		if !exists {
			return OfflineSigningAmounts{}, fmt.Errorf("input %d references an unknown or spent UTXO", index)
		}
		if actual.Value != claim.Value || actual.Address != claim.Address {
			return OfflineSigningAmounts{}, fmt.Errorf("input %d previous-output claim does not match trusted chain state", index)
		}
		if actual.Value > math.MaxInt64-amounts.InputTotal {
			return OfflineSigningAmounts{}, fmt.Errorf("input value overflow")
		}
		amounts.InputTotal += actual.Value
	}

	for index, output := range request.Transaction.Outputs {
		if output.Value > math.MaxInt64-amounts.OutputTotal {
			return OfflineSigningAmounts{}, fmt.Errorf("output value overflow")
		}
		amounts.OutputTotal += output.Value
		if amounts.OutputTotal < 0 {
			return OfflineSigningAmounts{}, fmt.Errorf("output value overflow")
		}
		_ = index
	}

	if amounts.OutputTotal > amounts.InputTotal {
		return OfflineSigningAmounts{}, fmt.Errorf("transaction outputs exceed authenticated inputs")
	}
	amounts.Fee = amounts.InputTotal - amounts.OutputTotal
	return amounts, nil
}
