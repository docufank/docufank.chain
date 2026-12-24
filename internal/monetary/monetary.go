package monetary

import "fmt"

const (
	// MaximumSupply adalah batas maksimum seluruh DOCU yang boleh diterbitkan.
	MaximumSupply int64 = 21_000_000

	// InitialBlockReward adalah reward awal untuk miner.
	InitialBlockReward int64 = 50

	// HalvingInterval adalah jumlah block untuk setiap periode halving.
	HalvingInterval = 210_000
)

// Subsidy menghitung reward mining berdasarkan tinggi block.
//
// Genesis block (height 0) tidak mendapatkan reward.
// Reward dibagi dua setiap 210.000 block.
// Karena satuan terkecil adalah 1 DOCU, pembagian menggunakan integer.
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

// ValidateIssuance memastikan penerbitan DOCU tidak melampaui maximum supply.
//
// totalIssued adalah jumlah DOCU yang sudah diterbitkan.
// amount adalah jumlah DOCU yang akan diterbitkan.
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

// RemainingSupply menghitung jumlah DOCU yang masih dapat diterbitkan.
func RemainingSupply(totalIssued int64) (int64, error) {
	if totalIssued < 0 || totalIssued > MaximumSupply {
		return 0, fmt.Errorf("invalid total issued amount")
	}

	return MaximumSupply - totalIssued, nil
}
