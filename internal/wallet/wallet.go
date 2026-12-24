package wallet

import (
	"encoding/json"
	"fmt"
	"os"

	"github.com/docufank/docufank.chain/internal/crypto"
)

type Account struct {
	Label   string `json:"label"`
	Address string `json:"address"`
	Public  string `json:"public"`
	Private string `json:"private"`
}

type Wallet struct {
	Accounts []Account `json:"accounts"`
}

func New() *Wallet {
	return &Wallet{}
}

func Load(path string) (*Wallet, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var w Wallet
	if err := json.Unmarshal(data, &w); err != nil {
		return nil, err
	}
	return &w, nil
}

func Save(path string, w *Wallet) error {
	data, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

func (w *Wallet) NewAccount(label string) (Account, error) {
	kp, err := crypto.GenerateKeyPair()
	if err != nil {
		return Account{}, err
	}
	acc := Account{
		Label:   label,
		Address: AddressFromPublic(kp.Public),
		Public:  kp.Public,
		Private: kp.Private,
	}
	w.Accounts = append(w.Accounts, acc)
	return acc, nil
}

func (w *Wallet) Import(label, privateHex string) (Account, error) {
	kp, err := crypto.KeyPairFromPrivate(privateHex)
	if err != nil {
		return Account{}, err
	}
	addr := AddressFromPublic(kp.Public)
	for _, a := range w.Accounts {
		if a.Address == addr {
			return Account{}, fmt.Errorf("account already exists: %s", addr)
		}
	}
	acc := Account{
		Label:   label,
		Address: addr,
		Public:  kp.Public,
		Private: kp.Private,
	}
	w.Accounts = append(w.Accounts, acc)
	return acc, nil
}

func (w *Wallet) ByAddress(addr string) (Account, bool) {
	for _, a := range w.Accounts {
		if a.Address == addr {
			return a, true
		}
	}
	return Account{}, false
}

func (w *Wallet) ByPublic(pub string) (Account, bool) {
	for _, a := range w.Accounts {
		if a.Public == pub {
			return a, true
		}
	}
	return Account{}, false
}
