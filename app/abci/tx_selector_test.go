package abci

import (
	"fmt"
	"math/big"
	"testing"
	"time"

	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"

	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	sdktestutil "github.com/cosmos/cosmos-sdk/testutil"
	sdk "github.com/cosmos/cosmos-sdk/types"
	banktypes "github.com/cosmos/cosmos-sdk/x/bank/types"
	"github.com/ethereum/go-ethereum/common"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	evmtypes "github.com/mezo-org/mezod/x/evm/types"
	"github.com/stretchr/testify/suite"
	protov2 "google.golang.org/protobuf/proto"
)

const testBlockMaxGas = 100_000

func TestTxSelectorTestSuite(t *testing.T) {
	suite.Run(t, new(TxSelectorTestSuite))
}

type TxSelectorTestSuite struct {
	suite.Suite

	ctx             sdk.Context
	storeKey        *storetypes.KVStoreKey
	clock           *fakeClock
	txs             map[string]sdk.Tx
	anteHandler     sdk.AnteHandler
	evmKeeper       *fakeEvmKeeper
	feeMarketKeeper *fakeFeeMarketKeeper
	selector        *TxSelector
}

func (s *TxSelectorTestSuite) SetupTest() {
	s.storeKey = storetypes.NewKVStoreKey("test")
	s.ctx = sdktestutil.DefaultContextWithDB(
		s.T(),
		s.storeKey,
		storetypes.NewTransientStoreKey("transient_test"),
	).Ctx.WithConsensusParams(cmtproto.ConsensusParams{
		Block: &cmtproto.BlockParams{MaxGas: testBlockMaxGas},
	})

	s.clock = &fakeClock{now: time.Unix(1_700_000_000, 0)}
	s.txs = make(map[string]sdk.Tx)
	s.anteHandler = func(ctx sdk.Context, _ sdk.Tx, _ bool) (sdk.Context, error) {
		return ctx, nil
	}
	s.evmKeeper = &fakeEvmKeeper{
		apply: func(sdk.Context, *ethtypes.Transaction) (*evmtypes.MsgEthereumTxResponse, error) {
			return &evmtypes.MsgEthereumTxResponse{GasUsed: 21_000}, nil
		},
	}
	s.feeMarketKeeper = &fakeFeeMarketKeeper{
		calculateBaseFee: func() *big.Int { return big.NewInt(1) },
	}

	s.selector = NewTxSelector(
		log.NewNopLogger(),
		s.decodeTx,
		func(ctx sdk.Context, tx sdk.Tx, simulate bool) (sdk.Context, error) {
			return s.anteHandler(ctx, tx, simulate)
		},
		s.evmKeeper,
		s.feeMarketKeeper,
		s.clock.Now,
	)
}

func (s *TxSelectorTestSuite) TestSelectLeavesOutTxWhoseAnteHandlerPanics() {
	txA := s.ethTx("a", 21_000)
	txB := s.ethTx("b", 21_000)
	txC := s.ethTx("c", 21_000)

	s.anteHandler = func(ctx sdk.Context, tx sdk.Tx, _ bool) (sdk.Context, error) {
		if tx.(*fakeTx).name == "b" {
			panic("ante handler panic")
		}
		return ctx, nil
	}

	selected := s.selector.Select(s.ctx, [][]byte{txA, txB, txC})

	s.Require().Equal([][]byte{txA, txC}, selected)
}

func (s *TxSelectorTestSuite) TestSelectCountsGasLimitOfEachKeptTx() {
	tests := []struct {
		name  string
		apply func() (*evmtypes.MsgEthereumTxResponse, error)
	}{
		{
			name: "message uses less gas than its gas limit",
			apply: func() (*evmtypes.MsgEthereumTxResponse, error) {
				return &evmtypes.MsgEthereumTxResponse{GasUsed: 21_000}, nil
			},
		},
		{
			name: "message returns an error",
			apply: func() (*evmtypes.MsgEthereumTxResponse, error) {
				return nil, fmt.Errorf("message error")
			},
		},
		{
			name: "message panics",
			apply: func() (*evmtypes.MsgEthereumTxResponse, error) {
				panic("message panic")
			},
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			s.SetupTest()

			// The gas limits of txA and txB sum above the block gas limit.
			// The gas limits of txA and txC sum to the block gas limit.
			txA := s.ethTx("a", 60_000)
			txB := s.ethTx("b", 50_000)
			txC := s.ethTx("c", 40_000)

			s.evmKeeper.apply = func(
				sdk.Context,
				*ethtypes.Transaction,
			) (*evmtypes.MsgEthereumTxResponse, error) {
				return test.apply()
			}

			selected := s.selector.Select(s.ctx, [][]byte{txA, txB, txC})

			s.Require().Equal([][]byte{txA, txC}, selected)
		})
	}
}

func (s *TxSelectorTestSuite) TestSelectKeepsEachTxWithNoBlockGasLimit() {
	tests := []struct {
		name   string
		params cmtproto.ConsensusParams
	}{
		{
			name:   "max gas of -1",
			params: cmtproto.ConsensusParams{Block: &cmtproto.BlockParams{MaxGas: -1}},
		},
		{
			name:   "no block parameters",
			params: cmtproto.ConsensusParams{},
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			s.SetupTest()

			txA := s.ethTx("a", 1_000_000_000)
			txB := s.ethTx("b", 1_000_000_000)

			selected := s.selector.Select(
				s.ctx.WithConsensusParams(test.params),
				[][]byte{txA, txB},
			)

			s.Require().Equal([][]byte{txA, txB}, selected)
		})
	}
}

func (s *TxSelectorTestSuite) TestSelectAppliesAnteWritesAndMessageWritesOfSuccessOnly() {
	tests := []struct {
		name          string
		apply         func() (*evmtypes.MsgEthereumTxResponse, error)
		expMessageSet bool
	}{
		{
			name: "message succeeds",
			apply: func() (*evmtypes.MsgEthereumTxResponse, error) {
				return &evmtypes.MsgEthereumTxResponse{GasUsed: 21_000}, nil
			},
			expMessageSet: true,
		},
		{
			name: "message returns an error",
			apply: func() (*evmtypes.MsgEthereumTxResponse, error) {
				return nil, fmt.Errorf("message error")
			},
			expMessageSet: false,
		},
		{
			name: "message panics",
			apply: func() (*evmtypes.MsgEthereumTxResponse, error) {
				panic("message panic")
			},
			expMessageSet: false,
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			s.SetupTest()

			txA := s.ethTx("a", 21_000)
			txB := s.ethTx("b", 21_000)
			nonceA := s.nonceOf("a")

			var messageSawAnteWrite, nextSawAnteWrite, nextSawMessageWrite bool

			s.anteHandler = func(ctx sdk.Context, tx sdk.Tx, _ bool) (sdk.Context, error) {
				store := ctx.KVStore(s.storeKey)
				if tx.(*fakeTx).name == "a" {
					store.Set([]byte("ante/a"), []byte{1})
				} else {
					nextSawAnteWrite = store.Has([]byte("ante/a"))
					nextSawMessageWrite = store.Has([]byte("message/a"))
				}
				return ctx, nil
			}
			s.evmKeeper.apply = func(
				ctx sdk.Context,
				tx *ethtypes.Transaction,
			) (*evmtypes.MsgEthereumTxResponse, error) {
				if tx.Nonce() != nonceA {
					return &evmtypes.MsgEthereumTxResponse{GasUsed: 21_000}, nil
				}
				store := ctx.KVStore(s.storeKey)
				messageSawAnteWrite = store.Has([]byte("ante/a"))
				store.Set([]byte("message/a"), []byte{1})
				return test.apply()
			}

			selected := s.selector.Select(s.ctx, [][]byte{txA, txB})

			s.Require().Equal([][]byte{txA, txB}, selected)
			s.Require().True(messageSawAnteWrite, "message must see the ante handler write")
			s.Require().True(nextSawAnteWrite, "next candidate must see the ante handler write")
			s.Require().Equal(test.expMessageSet, nextSawMessageWrite, "next candidate and the message write")
			s.Require().False(s.ctx.KVStore(s.storeKey).Has([]byte("ante/a")), "ctx must hold no write")
		})
	}
}

func (s *TxSelectorTestSuite) TestSelectCutsRequestOrderByGasLimitWhenBaseFeeStepPanics() {
	txA := s.ethTx("a", 60_000)
	txB := s.ethTx("b", 30_000)
	txC := s.ethTx("c", 20_000)
	txD := s.ethTx("d", 5_000)

	s.feeMarketKeeper.calculateBaseFee = func() *big.Int {
		panic("base fee panic")
	}

	// txC is the first transaction whose gas limit does not fit, so the
	// list stops before it, also when txD fits.
	selected := s.selector.Select(
		s.ctx,
		[][]byte{txA, []byte("not a tx"), txB, txC, txD},
	)

	s.Require().Equal([][]byte{txA, txB}, selected)
}

func (s *TxSelectorTestSuite) TestSelectStopsAfterSelectionBudget() {
	txA := s.ethTx("a", 21_000)
	txB := s.ethTx("b", 21_000)
	txC := s.ethTx("c", 21_000)

	s.anteHandler = func(ctx sdk.Context, tx sdk.Tx, _ bool) (sdk.Context, error) {
		if tx.(*fakeTx).name == "b" {
			s.clock.Advance(time.Second + time.Nanosecond)
		}
		return ctx, nil
	}

	selected := s.selector.Select(s.ctx, [][]byte{txA, txB, txC})

	s.Require().Equal([][]byte{txA, txB}, selected)
}

func (s *TxSelectorTestSuite) TestSelectLeavesOutTxWithoutOneValidEthereumMessage() {
	txA := s.ethTx("a", 21_000)

	s.txs["cosmos"] = &fakeTx{
		name: "cosmos",
		msgs: []sdk.Msg{&banktypes.MsgSend{}},
	}
	s.txs["invalid-message"] = &fakeTx{
		name: "invalid-message",
		// A gas limit of zero fails ValidateBasic of the message.
		msgs: []sdk.Msg{newEthMsg(102, 0)},
	}
	s.txs["two-messages"] = &fakeTx{
		name: "two-messages",
		msgs: []sdk.Msg{newEthMsg(100, 21_000), newEthMsg(101, 21_000)},
	}

	selected := s.selector.Select(
		s.ctx,
		[][]byte{
			[]byte("not a tx"),
			[]byte("cosmos"),
			[]byte("invalid-message"),
			[]byte("two-messages"),
			txA,
		},
	)

	s.Require().Equal([][]byte{txA}, selected)
}

// ethTx registers a transaction with one MsgEthereumTx in the fake decoder.
// The nonce of the message tells the transactions apart in the fake EVM
// keeper.
func (s *TxSelectorTestSuite) ethTx(name string, gasLimit uint64) []byte {
	nonce := uint64(len(s.txs))
	s.txs[name] = &fakeTx{
		name:  name,
		nonce: nonce,
		msgs:  []sdk.Msg{newEthMsg(nonce, gasLimit)},
	}
	return []byte(name)
}

func (s *TxSelectorTestSuite) nonceOf(name string) uint64 {
	return s.txs[name].(*fakeTx).nonce
}

func (s *TxSelectorTestSuite) decodeTx(txBytes []byte) (sdk.Tx, error) {
	tx, ok := s.txs[string(txBytes)]
	if !ok {
		return nil, fmt.Errorf("cannot decode tx")
	}
	return tx, nil
}

func newEthMsg(nonce uint64, gasLimit uint64) *evmtypes.MsgEthereumTx {
	to := common.Address{1}
	return evmtypes.NewTx(&evmtypes.EvmTxArgs{
		ChainID:   big.NewInt(31611),
		Nonce:     nonce,
		To:        &to,
		Amount:    big.NewInt(1),
		GasLimit:  gasLimit,
		GasFeeCap: big.NewInt(1),
		GasTipCap: big.NewInt(1),
		Accesses:  &ethtypes.AccessList{},
	})
}

type fakeTx struct {
	name  string
	nonce uint64
	msgs  []sdk.Msg
}

func (t *fakeTx) GetMsgs() []sdk.Msg { return t.msgs }

func (t *fakeTx) GetMsgsV2() ([]protov2.Message, error) { return nil, nil }

type fakeEvmKeeper struct {
	apply func(sdk.Context, *ethtypes.Transaction) (*evmtypes.MsgEthereumTxResponse, error)
}

func (k *fakeEvmKeeper) ApplyTransaction(
	ctx sdk.Context,
	tx *ethtypes.Transaction,
) (*evmtypes.MsgEthereumTxResponse, error) {
	return k.apply(ctx, tx)
}

type fakeFeeMarketKeeper struct {
	calculateBaseFee func() *big.Int
}

func (k *fakeFeeMarketKeeper) CalculateBaseFee(sdk.Context) *big.Int {
	return k.calculateBaseFee()
}

func (k *fakeFeeMarketKeeper) SetBaseFee(sdk.Context, *big.Int) {}

type fakeClock struct {
	now time.Time
}

func (c *fakeClock) Now() time.Time { return c.now }

func (c *fakeClock) Advance(d time.Duration) { c.now = c.now.Add(d) }
