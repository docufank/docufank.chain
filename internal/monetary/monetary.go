package monetary

import "fmt"

const (
	// Satuan terkecil DOCU.
	DufPerDOCU int64 = 100_000_000

	// Batas maksimum penerbitan.
	MaximumSupply int64 = 21_000_000 * DufPerDOCU

	// Alokasi genesis, termasuk dalam maximum supply.
	GenesisAllocation int64 = 7_000_000 * DufPerDOCU

	// Batas penerbitan dari mining.
	MiningAllocation int64 = MaximumSupply - GenesisAllocation

	// Reward awal mining: 33,33333333 DOCU.
	InitialBlockReward int64 = 3_333_333_333

	// Halving setiap 210.000 blok.
	HalvingInterval = 210_000
)

// Subsidy menghitung reward berdasarkan tinggi blok.
// Semua nilai menggunakan satuan duf.
// Genesis block tidak mendapatkan mining reward.
func Subsidy(height int) (int64, error) {
	if height < 0 {
		return 0, fmt.Errorf("block height cannot be negative")
	}

	if height == 0 {
		return 0, nil
	}

	reward := InitialBlockReward
	halvings := height / HalvingInterval

	for i := 0; i < halvings; i++ {
		reward /= 2

		if reward == 0 {
			return 0, nil
		}
	}

	return reward, nil
}

// ValidateIssuance memeriksa total penerbitan terhadap maximum supply.
// totalIssued harus mencakup genesis dan seluruh mining.
func ValidateIssuance(totalIssued, amount int64) error {
	if totalIssued < 0 {
		return fmt.Errorf("total issued cannot be negative")
	}

	if totalIssued > MaximumSupply {
		return fmt.Errorf("total issued exceeds maximum supply")
	}

	if amount < 0 {
		return fmt.Errorf("issuance amount cannot be negative")
	}

	if amount > MaximumSupply-totalIssued {
		return fmt.Errorf("maximum DOCUFANK supply exceeded")
	}

	return nil
}

// ValidateMiningIssuance membatasi penerbitan mining
// maksimal sebesar MiningAllocation.
func ValidateMiningIssuance(totalMiningIssued, amount int64) error {
	if totalMiningIssued < 0 || totalMiningIssued > MiningAllocation {
		return fmt.Errorf("invalid total mining issuance")
	}

	if amount < 0 {
		return fmt.Errorf("mining issuance cannot be negative")
	}

	if amount > MiningAllocation-totalMiningIssued {
		return fmt.Errorf("maximum mining allocation exceeded")
	}

	return nil
}

// RemainingSupply menghitung supply yang belum diterbitkan.
func RemainingSupply(totalIssued int64) (int64, error) {
	if totalIssued < 0 || totalIssued > MaximumSupply {
		return 0, fmt.Errorf("invalid total issued amount")
	}

	return MaximumSupply - totalIssued, nil
}

// RemainingMiningSupply menghitung sisa alokasi mining.
func RemainingMiningSupply(totalMiningIssued int64) (int64, error) {
	if totalMiningIssued < 0 || totalMiningIssued > MiningAllocation {
		return 0, fmt.Errorf("invalid total mining issuance")
	}

	return MiningAllocation - totalMiningIssued, nil
}
