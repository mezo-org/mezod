package abci

import (
	"math"
	"math/big"
	"time"

	"cosmossdk.io/log"
	storetypes "cosmossdk.io/store/types"

	sdk "github.com/cosmos/cosmos-sdk/types"
	ethtypes "github.com/ethereum/go-ethereum/core/types"
	evmtypes "github.com/mezo-org/mezod/x/evm/types"
)

// EvmKeeper is the part of the EVM keeper that the TxSelector uses.
type EvmKeeper interface {
	ApplyTransaction(
		ctx sdk.Context,
		tx *ethtypes.Transaction,
	) (*evmtypes.MsgEthereumTxResponse, error)
}

// FeeMarketKeeper is the part of the fee market keeper that the TxSelector
// uses.
type FeeMarketKeeper interface {
	CalculateBaseFee(ctx sdk.Context) *big.Int
	SetBaseFee(ctx sdk.Context, baseFee *big.Int)
}

// selectionBudget is the time after which Select stops and returns the
// transactions that it selected up to then. It bounds the time that
// PrepareProposal spends on the selection.
const selectionBudget = time.Second

// TxSelector selects the transactions of a block proposal. It verifies each
// candidate transaction with the ante handler, on a branch of the state, and
// selects the candidates by their gas limits.
type TxSelector struct {
	logger          log.Logger
	txDecoder       sdk.TxDecoder
	anteHandler     sdk.AnteHandler
	evmKeeper       EvmKeeper
	feeMarketKeeper FeeMarketKeeper
	now             func() time.Time
}

// NewTxSelector creates a new TxSelector instance.
func NewTxSelector(
	logger log.Logger,
	txDecoder sdk.TxDecoder,
	anteHandler sdk.AnteHandler,
	evmKeeper EvmKeeper,
	feeMarketKeeper FeeMarketKeeper,
	now func() time.Time,
) *TxSelector {
	return &TxSelector{
		logger:          logger,
		txDecoder:       txDecoder,
		anteHandler:     anteHandler,
		evmKeeper:       evmKeeper,
		feeMarketKeeper: feeMarketKeeper,
		now:             now,
	}
}

// Select returns the candidate transactions that the block proposal holds,
// in request order. It runs each candidate on a branch of the state of ctx,
// with the effects of the earlier selected candidates, and keeps a candidate
// when:
//   - it decodes to a transaction with one MsgEthereumTx,
//   - its gas limit fits in the block gas limit less the gas limits of the
//     kept candidates,
//   - it passes the ante handler.
//
// The gas limits of the kept candidates sum to at most the block gas limit.
// Select runs the message of each kept candidate, so that the next candidate
// runs on the state after it. A candidate whose message fails stays.
//
// Select writes nothing to the state of ctx. It stops after selectionBudget
// and returns the candidates that it kept up to then. After a panic outside
// a candidate, it returns the candidates in request order, cut at the first
// gas limit that does not fit in the block.
func (s *TxSelector) Select(ctx sdk.Context, txs [][]byte) (selected [][]byte) {
	var (
		start     time.Time
		maxGas    uint64
		gasLimits uint64
	)

	defer func() {
		if r := recover(); r != nil {
			s.logger.Error(
				"panic in proposal transaction selection; "+
					"returning the candidates cut by gas limit",
				"height", ctx.BlockHeight(),
				"panic", r,
			)
			selected = s.cutByGasLimit(txs, maxGas)
		}

		s.logger.Debug(
			"selected proposal transactions",
			"height", ctx.BlockHeight(),
			"candidates", len(txs),
			"selected", len(selected),
			"gas_limits", gasLimits,
			"duration", s.now().Sub(start),
		)
	}()

	start = s.now()
	maxGas = blockMaxGas(ctx)

	// The branch is never written to ctx. Its own event manager and gas meter
	// keep the events and the store gas of the selection out of ctx.
	branch := ctx.
		WithMultiStore(ctx.MultiStore().CacheMultiStore()).
		WithEventManager(sdk.NewEventManager()).
		WithGasMeter(storetypes.NewInfiniteGasMeter())

	// FinalizeBlock runs the transactions after BeginBlock of x/feemarket
	// sets the base fee of the new block.
	if baseFee := s.feeMarketKeeper.CalculateBaseFee(branch); baseFee != nil {
		s.feeMarketKeeper.SetBaseFee(branch, baseFee)
	}

	selected = make([][]byte, 0, len(txs))

	for _, txBytes := range txs {
		if s.now().Sub(start) > selectionBudget {
			break
		}

		tx, msg, ok := s.decode(txBytes)
		if !ok {
			continue
		}

		gasLimit := msg.GetGas()
		if gasLimit > maxGas-gasLimits {
			continue
		}

		msgCtx, ok := s.runAnteHandler(branch, txBytes, tx)
		if !ok {
			continue
		}

		s.runMessage(msgCtx, msg)
		gasLimits += gasLimit
		selected = append(selected, txBytes)
	}

	return selected
}

// decode returns the transaction and its single MsgEthereumTx. It returns
// false for bytes that do not decode, for a transaction that does not hold
// exactly one MsgEthereumTx, and for a message that fails ValidateBasic.
// FinalizeBlock rejects each of these before the ante handler. A panic counts
// as a rejection.
func (s *TxSelector) decode(
	txBytes []byte,
) (tx sdk.Tx, msg *evmtypes.MsgEthereumTx, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			tx, msg, ok = nil, nil, false
		}
	}()

	tx, err := s.txDecoder(txBytes)
	if err != nil {
		return nil, nil, false
	}

	msgs := tx.GetMsgs()
	if len(msgs) != 1 {
		return nil, nil, false
	}

	msg, ok = msgs[0].(*evmtypes.MsgEthereumTx)
	if !ok || msg.ValidateBasic() != nil {
		return nil, nil, false
	}

	return tx, msg, true
}

// runAnteHandler runs the ante handler of the candidate on a branch of
// branch, and writes the effects to branch when the ante handler passes. It
// returns the context for the message, as runTx of the Cosmos SDK baseapp
// builds it: the context that the ante handler returned, on the store of
// branch.
func (s *TxSelector) runAnteHandler(
	branch sdk.Context,
	txBytes []byte,
	tx sdk.Tx,
) (msgCtx sdk.Context, ok bool) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Debug(
				"panic in the ante handler of a proposal candidate",
				"height", branch.BlockHeight(),
				"panic", r,
			)
			ok = false
		}
	}()

	txCtx := branch.
		WithTxBytes(txBytes).
		WithGasMeter(storetypes.NewInfiniteGasMeter())

	anteStore := branch.MultiStore().CacheMultiStore()
	anteCtx := txCtx.
		WithMultiStore(anteStore).
		WithEventManager(sdk.NewEventManager())

	newCtx, err := s.anteHandler(anteCtx, tx, false)
	if err != nil {
		return sdk.Context{}, false
	}

	anteStore.Write()

	if newCtx.IsZero() {
		newCtx = txCtx
	}

	// The ante handler returns a context on anteStore. The writes of the
	// message must reach branch, so the context goes back to the store of
	// branch.
	return newCtx.WithMultiStore(branch.MultiStore()), true
}

// runMessage runs the message of the candidate on a branch of msgCtx, and
// writes the effects to the store of msgCtx when the message succeeds. A
// message that returns an error or panics writes nothing.
func (s *TxSelector) runMessage(
	msgCtx sdk.Context,
	msg *evmtypes.MsgEthereumTx,
) {
	defer func() {
		if r := recover(); r != nil {
			s.logger.Debug(
				"panic in the message of a proposal candidate",
				"height", msgCtx.BlockHeight(),
				"panic", r,
			)
		}
	}()

	msgStore := msgCtx.MultiStore().CacheMultiStore()
	_, err := s.evmKeeper.ApplyTransaction(
		msgCtx.
			WithMultiStore(msgStore).
			WithEventManager(sdk.NewEventManager()),
		msg.AsTransaction(),
	)
	if err != nil {
		return
	}

	msgStore.Write()
}

// cutByGasLimit returns the transactions in request order while the sum of
// their gas limits fits in maxGas. It stops at the first transaction that
// does not fit, and leaves out each transaction that decode rejects.
func (s *TxSelector) cutByGasLimit(txs [][]byte, maxGas uint64) [][]byte {
	selected := make([][]byte, 0, len(txs))
	gasLimits := uint64(0)

	for _, txBytes := range txs {
		_, msg, ok := s.decode(txBytes)
		if !ok {
			continue
		}

		gasLimit := msg.GetGas()
		if gasLimit > maxGas-gasLimits {
			break
		}

		gasLimits += gasLimit
		selected = append(selected, txBytes)
	}

	return selected
}

// blockMaxGas returns the block gas limit of the consensus parameters, or
// the largest uint64 when the block has no gas limit.
func blockMaxGas(ctx sdk.Context) uint64 {
	block := ctx.ConsensusParams().Block
	if block == nil || block.MaxGas <= 0 {
		return math.MaxUint64
	}

	return uint64(block.MaxGas)
}
