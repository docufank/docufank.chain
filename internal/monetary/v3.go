package monetary

import "fmt"

// Parameter moneter khusus protokol docufank V3.
// Tidak mengubah parameter maupun perilaku protokol V2.

const (
	V3InitialBlockReward int64 = 50 * DufPerDOCU

	V3HalvingInterval uint64 = 210_000

	V3FounderMiningAllocation int64 = 7_000_000 * DufPerDOCU
	V3PublicMiningAllocation  int64 = 14_000_000 * DufPerDOCU

	V3MaximumSupply int64 = 21_000_000 * DufPerDOCU

	V3GenesisAllocation int64 = 0
)

// SubsidyV3 menghitung subsidy berdasarkan tinggi blok.
//
// Genesis block (height 0) tidak memberikan subsidy.
// Halving pertama berlaku pada height 210000.
func SubsidyV3(height uint64) int64 {
	if height == 0 {
		return 0
	}

	halvings := height / V3HalvingInterval

	// Menghindari shift overflow dan menghasilkan subsidy nol
	// ketika seluruh nilai integer telah habis dibagi dua.
	if halvings >= 63 {
		return 0
	}

	return V3InitialBlockReward >> halvings
}

// ValidateV3Allocations memvalidasi total penerbitan founder
// dan public mining terhadap batas masing-masing pool.
func ValidateV3Allocations(founderIssued, publicIssued int64) error {
	if founderIssued < 0 {
		return fmt.Errorf(
			"V3 founder issuance cannot be negative: %d",
			founderIssued,
		)
	}

	if publicIssued < 0 {
		return fmt.Errorf(
			"V3 public issuance cannot be negative: %d",
			publicIssued,
		)
	}

	if founderIssued > V3FounderMiningAllocation {
		return fmt.Errorf(
			"V3 founder allocation exceeded: issued %d, maximum %d",
			founderIssued,
			V3FounderMiningAllocation,
		)
	}

	if publicIssued > V3PublicMiningAllocation {
		return fmt.Errorf(
			"V3 public allocation exceeded: issued %d, maximum %d",
			publicIssued,
			V3PublicMiningAllocation,
		)
	}

	totalIssued := founderIssued + publicIssued

	if totalIssued > V3MaximumSupply {
		return fmt.Errorf(
			"V3 maximum supply exceeded: issued %d, maximum %d",
			totalIssued,
			V3MaximumSupply,
		)
	}

	return nil
}

// V3RemainingFounderSupply menghitung sisa alokasi founder.
func V3RemainingFounderSupply(issued int64) (int64, error) {
	if issued < 0 {
		return 0, fmt.Errorf(
			"V3 founder issuance cannot be negative: %d",
			issued,
		)
	}

	if issued > V3FounderMiningAllocation {
		return 0, fmt.Errorf(
			"V3 founder allocation exceeded: %d",
			issued,
		)
	}

	return V3FounderMiningAllocation - issued, nil
}

// V3RemainingPublicSupply menghitung sisa alokasi public mining.
func V3RemainingPublicSupply(issued int64) (int64, error) {
	if issued < 0 {
		return 0, fmt.Errorf(
			"V3 public issuance cannot be negative: %d",
			issued,
		)
	}

	if issued > V3PublicMiningAllocation {
		return 0, fmt.Errorf(
			"V3 public allocation exceeded: %d",
			issued,
		)
	}

	return V3PublicMiningAllocation - issued, nil
}

// V3RemainingSupply menghitung total sisa supply V3.
func V3RemainingSupply(founderIssued, publicIssued int64) (int64, error) {
	if err := ValidateV3Allocations(founderIssued, publicIssued); err != nil {
		return 0, err
	}

	return V3MaximumSupply - (founderIssued + publicIssued), nil
}
