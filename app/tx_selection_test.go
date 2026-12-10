package app_test

import (
	"math/big"
	"testing"
	"time"

	storetypes "cosmossdk.io/store/types"

	abci "github.com/cometbft/cometbft/abci/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cosmos/cosmos-sdk/client"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/params"
	"github.com/stretchr/testify/suite"

	"github.com/mezo-org/mezod/app"
	appabci "github.com/mezo-org/mezod/app/abci"
	"github.com/mezo-org/mezod/crypto/ethsecp256k1"
	"github.com/mezo-org/mezod/encoding"
	"github.com/mezo-org/mezod/testutil"
	testutiltx "github.com/mezo-org/mezod/testutil/tx"
	"github.com/mezo-org/mezod/utils"
	evmtypes "github.com/mezo-org/mezod/x/evm/types"
)

const (
	// fundedAccounts is the number of accounts that the first block funds.
	fundedAccounts = 16
	// accountFunds is the balance of each funded account, in abtc.
	accountFunds = int64(1e18)
	// transferGasLimit is the gas limit of a plain transfer in the tests. Ten
	// such transfers fill the block gas limit of the test consensus
	// parameters.
	transferGasLimit = uint64(1_000_000)
)

type account struct {
	address common.Address
	key     *ethsecp256k1.PrivKey
	nonce   uint64
}

type TxSelectionTestSuite struct {
	suite.Suite

	app       *app.Mezo
	txConfig  client.TxConfig
	proposer  sdk.ConsAddress
	height    int64
	blockTime time.Time
	gasPrice  *big.Int
	accounts  []*account
	recipient common.Address
}

func TestTxSelectionTestSuite(t *testing.T) {
	suite.Run(t, new(TxSelectionTestSuite))
}

func (s *TxSelectionTestSuite) SetupTest() {
	s.app = app.EthSetup(false, nil)
	s.txConfig = encoding.MakeConfig(app.ModuleBasics).TxConfig
	s.height = 1
	s.blockTime = time.Unix(1_700_000_000, 0).UTC()
	s.gasPrice = big.NewInt(10_000_000_000)
	s.recipient = testutiltx.GenerateAddress()

	// The context of the first block writes to the state that InitChain
	// left, and the commit of the first block keeps the writes.
	ctx := s.app.BaseApp.NewContextLegacy(false, s.header())

	validators := s.app.PoaKeeper.GetAllValidators(ctx)
	s.Require().NotEmpty(validators)
	s.proposer = validators[0].GetConsAddress()

	s.accounts = make([]*account, fundedAccounts)
	for i := range s.accounts {
		address, key := testutiltx.NewAddrKey()
		s.Require().NoError(testutil.FundAccountWithBaseDenom(
			ctx,
			s.app.BankKeeper,
			s.app.BridgeKeeper,
			address.Bytes(),
			accountFunds,
		))
		s.accounts[i] = &account{address: address, key: key}
	}

	s.commitBlock(nil, nil)
}

// selectionCase is a list of candidates and the transactions that the
// selection returns for it.
type selectionCase struct {
	name  string
	build func(s *TxSelectionTestSuite) (candidates [][]byte, expected [][]byte)
}

func selectionCases() []selectionCase {
	return []selectionCase{
		{
			name: "transfers fit while the sum of their gas limits fits in the block gas limit",
			build: func(s *TxSelectionTestSuite) ([][]byte, [][]byte) {
				txs := make([][]byte, 12)
				for i := range txs {
					txs[i] = s.transfer(s.accounts[i], s.recipient, big.NewInt(1), transferGasLimit)
				}
				return txs, txs[:10]
			},
		},
		{
			name: "candidate with a nonce that an earlier candidate used is left out",
			build: func(s *TxSelectionTestSuite) ([][]byte, [][]byte) {
				account := s.accounts[1]

				earlier := s.transfer(s.accounts[0], s.recipient, big.NewInt(1), transferGasLimit)
				first := s.transfer(account, s.recipient, big.NewInt(1), params.TxGas)
				// The second transfer signs again with the nonce of the first.
				account.nonce--
				second := s.transfer(account, s.recipient, big.NewInt(2), params.TxGas)
				later := s.transfer(s.accounts[2], s.recipient, big.NewInt(1), transferGasLimit)

				return [][]byte{earlier, first, second, later},
					[][]byte{earlier, first, later}
			},
		},
		{
			name: "transaction with a gas limit equal to the block gas limit fits",
			build: func(s *TxSelectionTestSuite) ([][]byte, [][]byte) {
				tx := s.transfer(s.accounts[0], s.recipient, big.NewInt(1), s.blockMaxGas())
				return [][]byte{tx}, [][]byte{tx}
			},
		},
		{
			name: "transaction that does not fit in the gas left is left out and a later one fits",
			build: func(s *TxSelectionTestSuite) ([][]byte, [][]byte) {
				first := s.transfer(s.accounts[0], s.recipient, big.NewInt(1), transferGasLimit)
				// After the first transfer, less than the block gas limit is
				// left.
				tooBig := s.transfer(s.accounts[1], s.recipient, big.NewInt(1), s.blockMaxGas())
				later := s.transfer(s.accounts[2], s.recipient, big.NewInt(1), transferGasLimit)

				return [][]byte{first, tooBig, later}, [][]byte{first, later}
			},
		},
		{
			name: "bytes that do not decode are left out",
			build: func(s *TxSelectionTestSuite) ([][]byte, [][]byte) {
				tx := s.transfer(s.accounts[0], s.recipient, big.NewInt(1), transferGasLimit)
				return [][]byte{[]byte("not a tx"), tx}, [][]byte{tx}
			},
		},
	}
}

func (s *TxSelectionTestSuite) TestPrepareProposalSelectsTransactions() {
	// The selection runs also when vote extensions are not enabled.
	s.Require().Zero(s.queryContext().ConsensusParams().Abci.GetVoteExtensionsEnableHeight())

	for _, test := range selectionCases() {
		s.Run(test.name, func() {
			s.SetupTest()
			candidates, expected := test.build(s)

			selected := s.prepareProposal(candidates)

			s.Require().Equal(expected, selected)
		})
	}
}

func (s *TxSelectionTestSuite) TestFinalizeBlockExecutesSelectedTransactions() {
	for _, test := range selectionCases() {
		s.Run(test.name, func() {
			s.SetupTest()
			candidates, _ := test.build(s)
			selected := s.prepareProposal(candidates)

			results := s.commitBlock(selected, nil)

			s.Require().Len(results, len(selected))
			blockGas := int64(0)
			for i, result := range results {
				s.Require().Equal(uint32(0), result.Code, "tx %d: %s", i, result.Log)
				blockGas += result.GasUsed
			}
			s.Require().LessOrEqual(blockGas, app.DefaultConsensusParams.Block.MaxGas)
		})
	}
}

func (s *TxSelectionTestSuite) TestPrepareProposalReturnsEmptyListForNoCandidates() {
	selected := s.prepareProposal([][]byte{})

	s.Require().Empty(selected)
}

func (s *TxSelectionTestSuite) TestPrepareProposalLeavesOutTxBelowBaseFeeOfNewBlock() {
	// A block gas wanted at the block gas limit is above the gas target, so
	// the base fee of the next block rises.
	s.commitBlock(nil, func(ctx sdk.Context) {
		s.app.FeeMarketKeeper.SetBlockGasWanted(ctx, s.blockMaxGas())
	})

	ctx := s.queryContext()
	currentBaseFee := s.app.FeeMarketKeeper.GetBaseFee(ctx)
	newBaseFee := s.app.FeeMarketKeeper.CalculateBaseFee(ctx)
	s.Require().Equal(1, newBaseFee.Cmp(new(big.Int).Add(currentBaseFee, big.NewInt(1))))

	// The gas price is above the current base fee and below the base fee of
	// the new block.
	gasPrice := new(big.Int).Add(currentBaseFee, newBaseFee)
	gasPrice.Div(gasPrice, big.NewInt(2))

	belowNewBaseFee := s.transferWithGasPrice(
		s.accounts[0],
		s.recipient,
		big.NewInt(1),
		params.TxGas,
		gasPrice,
	)
	aboveNewBaseFee := s.transfer(s.accounts[1], s.recipient, big.NewInt(1), params.TxGas)

	selected := s.prepareProposal([][]byte{belowNewBaseFee, aboveNewBaseFee})

	s.Require().Equal([][]byte{aboveNewBaseFee}, selected)
}

func (s *TxSelectionTestSuite) TestSelectLeavesContextOfCallerUnchanged() {
	// A block gas wanted at the block gas limit makes the base fee of the new
	// block differ from the stored base fee.
	s.commitBlock(nil, func(ctx sdk.Context) {
		s.app.FeeMarketKeeper.SetBlockGasWanted(ctx, s.blockMaxGas())
	})

	account := s.accounts[0]
	tx := s.transfer(account, s.recipient, big.NewInt(1_000), transferGasLimit)

	ctx := s.queryContext().
		WithGasMeter(storetypes.NewInfiniteGasMeter()).
		WithBlockGasMeter(storetypes.NewGasMeter(s.blockMaxGas())).
		WithEventManager(sdk.NewEventManager())

	baseFeeBefore := s.app.FeeMarketKeeper.GetBaseFee(ctx)
	s.Require().NotEqual(0, s.app.FeeMarketKeeper.CalculateBaseFee(ctx).Cmp(baseFeeBefore))
	balanceBefore := s.balance(account.address)
	nonceBefore := s.app.EvmKeeper.GetAccountOrEmpty(ctx, account.address).Nonce
	gasBefore := ctx.GasMeter().GasConsumed()
	blockGasBefore := ctx.BlockGasMeter().GasConsumed()

	selector := appabci.NewTxSelector(
		s.app.Logger(),
		s.app.GetTxConfig().TxDecoder(),
		s.app.AnteHandler(),
		s.app.EvmKeeper,
		s.app.FeeMarketKeeper,
		time.Now,
	)
	selected := selector.Select(ctx, [][]byte{tx})

	s.Require().Equal([][]byte{tx}, selected)
	s.Require().Empty(ctx.EventManager().Events(), "events")
	s.Require().Equal(blockGasBefore, ctx.BlockGasMeter().GasConsumed(), "block gas meter")
	s.Require().Equal(gasBefore, ctx.GasMeter().GasConsumed(), "gas meter")
	s.Require().Equal(baseFeeBefore, s.app.FeeMarketKeeper.GetBaseFee(ctx), "base fee")
	s.Require().Equal(balanceBefore, s.balance(account.address), "balance")
	s.Require().Equal(nonceBefore, s.app.EvmKeeper.GetAccountOrEmpty(ctx, account.address).Nonce, "nonce")
}

// header returns the block header of the current height.
func (s *TxSelectionTestSuite) header() cmtproto.Header {
	return cmtproto.Header{
		ChainID:         utils.TestnetChainID + "-1",
		Height:          s.height,
		Time:            s.blockTime,
		ProposerAddress: s.proposer,
	}
}

// queryContext returns a context on the committed state, for the current
// height.
func (s *TxSelectionTestSuite) queryContext() sdk.Context {
	ctx := s.app.BaseApp.NewUncachedContext(false, s.header())
	return ctx.WithConsensusParams(s.app.GetConsensusParams(ctx))
}

func (s *TxSelectionTestSuite) blockMaxGas() uint64 {
	return uint64(app.DefaultConsensusParams.Block.MaxGas) //nolint:gosec // The test consensus parameters set a positive MaxGas.
}

func (s *TxSelectionTestSuite) balance(address common.Address) *big.Int {
	ctx := s.queryContext()
	return s.app.EvmKeeper.GetAccountOrEmpty(ctx, address).Balance.ToBig()
}

func (s *TxSelectionTestSuite) prepareProposal(txs [][]byte) [][]byte {
	res, err := s.app.PrepareProposal(&abci.RequestPrepareProposal{
		Height:          s.height,
		Time:            s.blockTime,
		ProposerAddress: s.proposer,
		Txs:             txs,
		MaxTxBytes:      1 << 20,
	})
	s.Require().NoError(err)
	return res.Txs
}

// commitBlock runs FinalizeBlock with the given transactions and commits the
// block. The beforeCommit function, when given, writes to the state of the
// block after FinalizeBlock.
func (s *TxSelectionTestSuite) commitBlock(
	txs [][]byte,
	beforeCommit func(ctx sdk.Context),
) []*abci.ExecTxResult {
	res, err := s.app.FinalizeBlock(&abci.RequestFinalizeBlock{
		Height:          s.height,
		Time:            s.blockTime,
		ProposerAddress: s.proposer,
		Txs:             txs,
	})
	s.Require().NoError(err)

	if beforeCommit != nil {
		// FinalizeBlock already wrote its state branch to the root store, so
		// the writes go to the root store too.
		beforeCommit(s.app.BaseApp.NewUncachedContext(false, s.header()))
	}

	_, err = s.app.Commit()
	s.Require().NoError(err)

	s.height++
	s.blockTime = s.blockTime.Add(time.Second)

	return res.TxResults
}

func (s *TxSelectionTestSuite) transfer(
	from *account,
	to common.Address,
	amount *big.Int,
	gasLimit uint64,
) []byte {
	return s.transferWithGasPrice(from, to, amount, gasLimit, s.gasPrice)
}

func (s *TxSelectionTestSuite) transferWithGasPrice(
	from *account,
	to common.Address,
	amount *big.Int,
	gasLimit uint64,
	gasPrice *big.Int,
) []byte {
	return s.signTx(from, &evmtypes.EvmTxArgs{
		To:       &to,
		Amount:   amount,
		GasLimit: gasLimit,
		GasPrice: gasPrice,
	})
}

// signTx signs the transaction with the key of the sender and the next nonce
// of the sender, and returns the encoded transaction.
func (s *TxSelectionTestSuite) signTx(from *account, args *evmtypes.EvmTxArgs) []byte {
	args.ChainID = s.app.EvmKeeper.ChainID()
	args.Nonce = from.nonce
	from.nonce++

	msg := evmtypes.NewTx(args)
	msg.From = from.address.Hex()

	tx, err := testutiltx.PrepareEthTx(s.txConfig, s.app, from.key, msg)
	s.Require().NoError(err)

	txBytes, err := s.txConfig.TxEncoder()(tx)
	s.Require().NoError(err)
	return txBytes
}
