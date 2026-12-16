package keys_test

import (
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	"github.com/cosmos/cosmos-sdk/client"
	"github.com/cosmos/cosmos-sdk/codec"
	"github.com/cosmos/cosmos-sdk/codec/types"
	"github.com/cosmos/cosmos-sdk/crypto/keyring"
	sdk "github.com/cosmos/cosmos-sdk/types"

	clientkeys "github.com/mezo-org/mezod/client/keys"
	cryptocodec "github.com/mezo-org/mezod/crypto/codec"
	"github.com/mezo-org/mezod/crypto/hd"
	mezokeyring "github.com/mezo-org/mezod/crypto/keyring"
	enccodec "github.com/mezo-org/mezod/encoding/codec"
)

const (
	testKeyName         = "validator"
	testPassphrase      = "testpass1234"
	testWrongPassphrase = "wrongpass1234"
)

var testCodec codec.Codec

func init() {
	// Sets the global amino codec that decrypts the exported key armor.
	cryptocodec.RegisterCrypto(codec.NewLegacyAmino())

	interfaceRegistry := types.NewInterfaceRegistry()
	enccodec.RegisterInterfaces(interfaceRegistry)
	testCodec = codec.NewProtoCodec(interfaceRegistry)
}

func TestExtractPrivateKey_FileBackendReadsPassphraseFromInput(t *testing.T) {
	tests := map[string]string{
		"one correct line":                 testPassphrase + "\n",
		"one correct line with no newline": testPassphrase,
		"correct line repeated past the read buffer": strings.Repeat(
			testPassphrase+"\n",
			1000,
		),
		"wrong line, then correct line": testWrongPassphrase + "\n" +
			testPassphrase + "\n",
	}

	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			clientCtx := newClientCtx(t)
			expectedAddress := createKey(t, clientCtx, keyring.BackendFile)

			privateKey, err := clientkeys.ExtractPrivateKey(
				clientCtx.WithKeyring(
					openKeyring(t, clientCtx, keyring.BackendFile, input),
				),
				testKeyName,
			)

			require.NoError(t, err)
			require.Equal(
				t,
				expectedAddress,
				crypto.PubkeyToAddress(privateKey.PublicKey),
			)
		})
	}
}

func TestExtractPrivateKey_FileBackendRejectsWrongPassphrase(t *testing.T) {
	clientCtx := newClientCtx(t)
	createKey(t, clientCtx, keyring.BackendFile)

	_, err := clientkeys.ExtractPrivateKey(
		clientCtx.WithKeyring(
			openKeyring(
				t,
				clientCtx,
				keyring.BackendFile,
				strings.Repeat(testWrongPassphrase+"\n", 3),
			),
		),
		testKeyName,
	)

	require.ErrorContains(t, err, "too many failed passphrase attempts")
}

func TestExtractPrivateKey_TestBackendNeedsNoInput(t *testing.T) {
	clientCtx := newClientCtx(t)
	expectedAddress := createKey(t, clientCtx, keyring.BackendTest)

	privateKey, err := clientkeys.ExtractPrivateKey(
		clientCtx.WithKeyring(
			openKeyring(t, clientCtx, keyring.BackendTest, ""),
		),
		testKeyName,
	)

	require.NoError(t, err)
	require.Equal(
		t,
		expectedAddress,
		crypto.PubkeyToAddress(privateKey.PublicKey),
	)
}

func newClientCtx(t *testing.T) client.Context {
	return client.Context{}.
		WithCodec(testCodec).
		WithKeyringDir(t.TempDir()).
		WithKeyringOptions(mezokeyring.Option())
}

// createKey adds a new key to the keyring in the keyring directory of
// clientCtx and returns the Ethereum address of the key.
func createKey(
	t *testing.T,
	clientCtx client.Context,
	backend string,
) common.Address {
	// A new file keyring asks for the passphrase twice.
	kr := openKeyring(
		t,
		clientCtx,
		backend,
		testPassphrase+"\n"+testPassphrase+"\n",
	)

	record, _, err := kr.NewMnemonic(
		testKeyName,
		keyring.English,
		sdk.FullFundraiserPath,
		keyring.DefaultBIP39Passphrase,
		hd.EthSecp256k1,
	)
	require.NoError(t, err)

	pubKey, err := record.GetPubKey()
	require.NoError(t, err)

	return common.BytesToAddress(pubKey.Address())
}

// openKeyring opens a new keyring instance that reads the passphrase from
// input. A new instance has no cached passphrase. WithInput sets up the same
// shared input buffer as the mezod commands.
func openKeyring(
	t *testing.T,
	clientCtx client.Context,
	backend string,
	input string,
) keyring.Keyring {
	kr, err := client.NewKeyringFromBackend(
		clientCtx.WithInput(strings.NewReader(input)),
		backend,
	)
	require.NoError(t, err)

	return kr
}
