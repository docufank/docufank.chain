package bridgev2

import (
	"errors"
	"strings"
)

type Network string

const (
	NetworkDocufank Network = "docufank"
	NetworkFractal  Network = "fractal"
)

type Direction string

const (
	NativeToFractal Direction = "native_to_fractal"
	FractalToNative Direction = "fractal_to_native"
)

type Status string

const (
	StatusPending        Status = "pending"
	StatusLocked         Status = "locked"
	StatusProofVerified  Status = "proof_verified"
	StatusMintPending    Status = "mint_pending"
	StatusMinted         Status = "minted"
	StatusBurned         Status = "burned"
	StatusReleasePending Status = "release_pending"
	StatusReleased       Status = "released"
	StatusRejected       Status = "rejected"
	StatusPaused         Status = "paused"
)

type Transfer struct {
	ID        string    `json:"id"`
	Nonce     uint64    `json:"nonce"`
	Direction Direction `json:"direction"`
	Status    Status    `json:"status"`

	AmountDUF int64 `json:"amount_duf"`

	SourceNetwork      Network `json:"source_network"`
	DestinationNetwork Network `json:"destination_network"`

	SourceTxID      string `json:"source_txid,omitempty"`
	SourceBlockHash string `json:"source_block_hash,omitempty"`
	SourceHeight    uint64 `json:"source_height,omitempty"`

	DestinationTxID string `json:"destination_txid,omitempty"`

	CreatedAt int64 `json:"created_at"`
	UpdatedAt int64 `json:"updated_at"`
}

func (t Transfer) Validate() error {
	if strings.TrimSpace(t.ID) == "" {
		return errors.New("transfer ID is required")
	}

	if t.AmountDUF <= 0 {
		return errors.New("amount must be positive")
	}

	if t.Nonce == 0 {
		return errors.New("nonce must be positive")
	}

	switch t.Direction {
	case NativeToFractal:
		if t.SourceNetwork != NetworkDocufank ||
			t.DestinationNetwork != NetworkFractal {
			return errors.New("invalid native-to-fractal networks")
		}

	case FractalToNative:
		if t.SourceNetwork != NetworkFractal ||
			t.DestinationNetwork != NetworkDocufank {
			return errors.New("invalid fractal-to-native networks")
		}

	default:
		return errors.New("invalid bridge direction")
	}

	switch t.Status {
	case StatusPending,
		StatusLocked,
		StatusProofVerified,
		StatusMintPending,
		StatusMinted,
		StatusBurned,
		StatusReleasePending,
		StatusReleased,
		StatusRejected,
		StatusPaused:
		return nil

	default:
		return errors.New("invalid bridge status")
	}
}
