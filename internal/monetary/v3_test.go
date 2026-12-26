package monetary

import "testing"

func TestSubsidyV3(t *testing.T) {
	tests := []struct {
		name   string
		height uint64
		want   int64
	}{
		{
			name:   "genesis has no subsidy",
			height: 0,
			want:   0,
		},
		{
			name:   "initial subsidy",
			height: 1,
			want:   50 * DufPerDOCU,
		},
		{
			name:   "last block before first halving",
			height: 209999,
			want:   50 * DufPerDOCU,
		},
		{
			name:   "first halving",
			height: 210000,
			want:   25 * DufPerDOCU,
		},
		{
			name:   "second halving",
			height: 420000,
			want:   1250000000,
		},
		{
			name:   "third halving",
			height: 630000,
			want:   625000000,
		},
		{
			name:   "large height produces zero",
			height: 63 * V3HalvingInterval,
			want:   0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := SubsidyV3(tt.height)

			if got != tt.want {
				t.Fatalf(
					"SubsidyV3(%d) = %d, want %d",
					tt.height,
					got,
					tt.want,
				)
			}
		})
	}
}

func TestValidateV3Allocations(t *testing.T) {
	tests := []struct {
		name      string
		founder   int64
		public    int64
		wantError bool
	}{
		{
			name:      "zero issuance",
			founder:   0,
			public:    0,
			wantError: false,
		},
		{
			name:      "valid founder allocation",
			founder:   7_000_000 * DufPerDOCU,
			public:    0,
			wantError: false,
		},
		{
			name:      "valid public allocation",
			founder:   0,
			public:    14_000_000 * DufPerDOCU,
			wantError: false,
		},
		{
			name:      "maximum supply",
			founder:   7_000_000 * DufPerDOCU,
			public:    14_000_000 * DufPerDOCU,
			wantError: false,
		},
		{
			name:      "negative founder issuance",
			founder:   -1,
			public:    0,
			wantError: true,
		},
		{
			name:      "negative public issuance",
			founder:   0,
			public:    -1,
			wantError: true,
		},
		{
			name:      "founder cap exceeded",
			founder:   7_000_000*DufPerDOCU + 1,
			public:    0,
			wantError: true,
		},
		{
			name:      "public cap exceeded",
			founder:   0,
			public:    14_000_000*DufPerDOCU + 1,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := ValidateV3Allocations(tt.founder, tt.public)

			if tt.wantError && err == nil {
				t.Fatal("expected error, got nil")
			}

			if !tt.wantError && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestV3RemainingFounderSupply(t *testing.T) {
	remaining, err := V3RemainingFounderSupply(
		2_000_000 * DufPerDOCU,
	)

	if err != nil {
		t.Fatal(err)
	}

	want := 5_000_000 * DufPerDOCU

	if remaining != want {
		t.Fatalf("remaining = %d, want %d", remaining, want)
	}
}

func TestV3RemainingPublicSupply(t *testing.T) {
	remaining, err := V3RemainingPublicSupply(
		4_000_000 * DufPerDOCU,
	)

	if err != nil {
		t.Fatal(err)
	}

	want := 10_000_000 * DufPerDOCU

	if remaining != want {
		t.Fatalf("remaining = %d, want %d", remaining, want)
	}
}

func TestV3RemainingSupply(t *testing.T) {
	founder := 2_000_000 * DufPerDOCU
	public := 4_000_000 * DufPerDOCU

	remaining, err := V3RemainingSupply(founder, public)
	if err != nil {
		t.Fatal(err)
	}

	want := 15_000_000 * DufPerDOCU

	if remaining != want {
		t.Fatalf("remaining = %d, want %d", remaining, want)
	}
}

func TestV3RemainingSupplyRejectsInvalidIssuance(t *testing.T) {
	_, err := V3RemainingSupply(
		8_000_000*DufPerDOCU,
		0,
	)

	if err == nil {
		t.Fatal("expected allocation validation error")
	}
}
