package monetary

import "testing"

func TestSubsidy(t *testing.T) {
	tests := []struct {
		height int
		want   int64
	}{
		{0, 0},
		{1, 3_333_333_333},
		{209999, 3_333_333_333},
		{210000, 1_666_666_666},
		{419999, 1_666_666_666},
		{420000, 833_333_333},
		{630000, 416_666_666},
		{840000, 208_333_333},
		{1050000, 104_166_666},
		{6300000, 3},
		{6510000, 1},
		{6720000, 0},
	}

	for _, tt := range tests {
		got, err := Subsidy(tt.height)
		if err != nil {
			t.Fatalf("Subsidy(%d): %v", tt.height, err)
		}

		if got != tt.want {
			t.Errorf("Subsidy(%d) = %d, want %d",
				tt.height, got, tt.want)
		}
	}
}

func TestSubsidyRejectsNegativeHeight(t *testing.T) {
	if _, err := Subsidy(-1); err == nil {
		t.Fatal("expected error for negative height")
	}
}

func TestValidateIssuance(t *testing.T) {
	tests := []struct {
		name        string
		totalIssued int64
		amount      int64
		wantError   bool
	}{
		{"valid issuance", GenesisAllocation, InitialBlockReward, false},
		{"exact maximum", MaximumSupply - 1, 1, false},
		{"exceeds maximum", MaximumSupply, 1, true},
		{"negative amount", 100, -1, true},
		{"negative total", -1, 50, true},
		{"total exceeds maximum", MaximumSupply + 1, 0, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateIssuance(tt.totalIssued, tt.amount)
			if (err != nil) != tt.wantError {
				t.Fatalf("error = %v, wantError = %v",
					err, tt.wantError)
			}
		})
	}
}

func TestValidateMiningIssuance(t *testing.T) {
	if err := ValidateMiningIssuance(0, InitialBlockReward); err != nil {
		t.Fatal(err)
	}

	if err := ValidateMiningIssuance(
		MiningAllocation,
		1,
	); err == nil {
		t.Fatal("expected mining allocation limit error")
	}

	if err := ValidateMiningIssuance(
		MiningAllocation-1,
		1,
	); err != nil {
		t.Fatal(err)
	}
}

func TestRemainingSupply(t *testing.T) {
	got, err := RemainingSupply(GenesisAllocation)
	if err != nil {
		t.Fatal(err)
	}

	if got != MiningAllocation {
		t.Fatalf("got %d, want %d", got, MiningAllocation)
	}
}

func TestRemainingMiningSupply(t *testing.T) {
	got, err := RemainingMiningSupply(0)
	if err != nil {
		t.Fatal(err)
	}

	if got != MiningAllocation {
		t.Fatalf("got %d, want %d", got, MiningAllocation)
	}
}

func TestTotalMiningSubsidy(t *testing.T) {
	var total int64

	for height := 1; ; height++ {
		reward, err := Subsidy(height)
		if err != nil {
			t.Fatal(err)
		}

		if reward == 0 {
			break
		}

		total += reward * HalvingInterval
		height += HalvingInterval - 1
	}

	const expected int64 = 1_399_999_996_500_000

	if total != expected {
		t.Fatalf("total mining subsidy = %d, want %d", total, expected)
	}

	if total > MiningAllocation {
		t.Fatal("mining subsidy exceeds mining allocation")
	}
}
