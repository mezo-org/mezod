package abci

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"cosmossdk.io/log"

	cmtabci "github.com/cometbft/cometbft/abci/types"
	cmtproto "github.com/cometbft/cometbft/proto/tendermint/types"
	cmttypes "github.com/cometbft/cometbft/types"
	servermock "github.com/cosmos/cosmos-sdk/server/mock"
	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/mezo-org/mezod/app/abci/types"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
)

func TestProposalHandlerTestSuite(t *testing.T) {
	suite.Run(t, new(ProposalHandlerTestSuite))
}

type ProposalHandlerTestSuite struct {
	suite.Suite

	logger     log.Logger
	ctx        sdk.Context
	maxTxBytes int64
	handler    *ProposalHandler
}

func (s *ProposalHandlerTestSuite) SetupTest() {
	s.logger = log.NewNopLogger()

	s.ctx = sdk.NewContext(
		servermock.NewCommitMultiStore(),
		cmtproto.Header{},
		false,
		s.logger,
	)

	// Enable vote extensions at height 100.
	s.ctx = s.ctx.WithConsensusParams(cmtproto.ConsensusParams{
		Abci: &cmtproto.ABCIParams{
			VoteExtensionsEnableHeight: 100,
		},
	})

	s.maxTxBytes = 50
}

func (s *ProposalHandlerTestSuite) TestPrepareProposal() {
	tests := []struct {
		name               string
		subHandlersFn      func(*cmtabci.RequestPrepareProposal) map[VoteExtensionPart]IProposalHandler
		reqHeight          int64
		reqTxs             [][]byte
		expectedInjectedTx *types.InjectedTx
		expectedChainTxs   [][]byte // regular chain txs being part of the proposal
		errContains        string
	}{
		{
			name: "vote extensions not enabled",
			subHandlersFn: func(
				_ *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				return nil
			},
			// Vote extensions become enabled at height 100. However, the proposal
			// handler looks at the vote extensions from the previous block, so
			// from the handler's perspective, they are not enabled yet. The proposal
			// handler becomes fully functional at height 101.
			reqHeight:          100,
			reqTxs:             txsVector("tx1", "tx2"),
			expectedInjectedTx: nil,
			expectedChainTxs:   txsVector("tx1", "tx2"),
			errContains:        "",
		},
		{
			name: "no sub-handlers",
			subHandlersFn: func(
				_ *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				return nil
			},
			reqHeight:          101,
			reqTxs:             txsVector("tx1", "tx2"),
			expectedInjectedTx: nil,
			expectedChainTxs:   nil,
			errContains:        "all sub-handlers failed to prepare proposal",
		},
		{
			name: "single sub-handler injecting non-empty pseudo-tx",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx1")},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2"),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "single sub-handler injecting non-empty pseudo-tx as only tx in proposal",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx1")},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector(),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
			},
			expectedChainTxs: txsVector(),
			errContains:      "",
		},
		{
			name: "single sub-handler injecting empty pseudo-tx",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append([][]byte{{}}, req.Txs...),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2"),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{1: {}},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "single sub-handler injecting nil pseudo-tx",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append([][]byte{nil}, req.Txs...),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2"),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{1: {}},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "single sub-handler returning error",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					nil,
					fmt.Errorf("sub-handler error"),
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight:          101,
			reqTxs:             txsVector("tx1", "tx2"),
			expectedInjectedTx: nil,
			expectedChainTxs:   nil,
			errContains:        "all sub-handlers failed to prepare proposal",
		},
		{
			name: "multiple sub-handlers - all injecting non-empty pseudo-txs",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx1")},
							req.Txs...,
						),
					},
					nil,
				)

				subHandler2.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx2")},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2"),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{
					1: []byte("pseudoTx1"),
					2: []byte("pseudoTx2"),
				},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "multiple sub-handlers - one injecting empty pseudo-tx",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append([][]byte{{}}, req.Txs...),
					},
					nil,
				)

				subHandler2.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx2")},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2"),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{
					1: {},
					2: []byte("pseudoTx2"),
				},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "multiple sub-handlers - one injecting nil pseudo-tx",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append([][]byte{nil}, req.Txs...),
					},
					nil,
				)

				subHandler2.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx2")},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2"),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{
					1: {},
					2: []byte("pseudoTx2"),
				},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "multiple sub-handlers - one returning error",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					nil,
					fmt.Errorf("sub-handler 1 error"),
				)

				subHandler2.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx2")},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2"),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{
					2: []byte("pseudoTx2"),
				},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "multiple sub-handlers - all returning errors",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					nil,
					fmt.Errorf("sub-handler 1 error"),
				)

				subHandler2.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					nil,
					fmt.Errorf("sub-handler 2 error"),
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight:          101,
			reqTxs:             txsVector("tx1", "tx2"),
			expectedInjectedTx: nil,
			expectedChainTxs:   nil,
			errContains:        "all sub-handlers failed to prepare proposal",
		},
		{
			name: "max tx bytes exceeded - chain txs",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte("pseudoTx1")},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxs:    txsVector("tx1", "tx2", strings.Repeat("bigTx", 10)),
			expectedInjectedTx: &types.InjectedTx{
				Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
			},
			expectedChainTxs: txsVector("tx1", "tx2"),
			errContains:      "",
		},
		{
			name: "max tx bytes exceeded - injected pseudo-tx",
			subHandlersFn: func(
				req *cmtabci.RequestPrepareProposal,
			) map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.prepareProposalHandler.On(
					"call",
					mock.Anything,
					req,
				).Return(
					&cmtabci.ResponsePrepareProposal{
						Txs: append(
							[][]byte{[]byte(strings.Repeat("bigPseudoTx1", 10))},
							req.Txs...,
						),
					},
					nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight:          101,
			reqTxs:             txsVector("tx1", "tx2"),
			expectedInjectedTx: nil,
			expectedChainTxs:   txsVector(),
			errContains:        "",
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			s.SetupTest()

			req := &cmtabci.RequestPrepareProposal{
				// Fill only the fields that are used in the tests.
				Height:     test.reqHeight,
				Txs:        test.reqTxs,
				MaxTxBytes: s.maxTxBytes,
			}

			subHandlers := test.subHandlersFn(req)

			s.handler = &ProposalHandler{
				logger:      s.logger,
				subHandlers: subHandlers,
				txSelector:  passThroughTxSelector{},
			}

			res, err := s.handler.PrepareProposalHandler()(s.ctx, req)

			for _, subHandler := range subHandlers {
				subHandler.(*mockProposalHandler).prepareProposalHandler.AssertCalled(
					s.T(),
					"call",
					s.ctx,
					req,
				)
			}

			if len(test.errContains) == 0 {
				s.Require().NoError(err, "expected no error")
			} else {
				// ErrorContains checks if the error is non-nil so no need
				// for an explicit check here.
				s.Require().ErrorContains(
					err,
					test.errContains,
					"expected different error message",
				)
			}

			var actualInjectedTx *types.InjectedTx
			var actualChainTxs [][]byte

			if res != nil {
				if injectedTxBytes := extractInjectedTx(req, res); len(injectedTxBytes) > 0 {
					actualInjectedTx = new(types.InjectedTx)
					err = actualInjectedTx.Unmarshal(injectedTxBytes)
					s.Require().NoError(err)

					actualChainTxs = res.Txs[1:]
				} else {
					actualChainTxs = res.Txs
				}
			}

			s.Require().Equal(
				test.expectedInjectedTx,
				actualInjectedTx,
				"expected different injected pseudo-tx",
			)

			s.Require().Equal(
				test.expectedChainTxs,
				actualChainTxs,
				"expected different chain transactions",
			)
		})
	}
}

func (s *ProposalHandlerTestSuite) TestPrepareProposalUsesSelectedTxs() {
	req := &cmtabci.RequestPrepareProposal{
		Height:     101,
		Txs:        txsVector("tx1", "tx2", "tx3"),
		MaxTxBytes: s.maxTxBytes,
	}
	selectedTxs := txsVector("tx3", "tx1")

	selectedReq := *req
	selectedReq.Txs = selectedTxs

	subHandler := newMockProposalHandler()
	subHandler.prepareProposalHandler.On(
		"call",
		mock.Anything,
		&selectedReq,
	).Return(
		&cmtabci.ResponsePrepareProposal{
			Txs: append([][]byte{[]byte("pseudoTx1")}, selectedTxs...),
		},
		nil,
	)

	s.handler = &ProposalHandler{
		logger: s.logger,
		subHandlers: map[VoteExtensionPart]IProposalHandler{
			VoteExtensionPart(1): subHandler,
		},
		txSelector: fixedTxSelector{txs: selectedTxs},
	}

	res, err := s.handler.PrepareProposalHandler()(s.ctx, req)
	s.Require().NoError(err)

	subHandler.prepareProposalHandler.AssertCalled(s.T(), "call", s.ctx, &selectedReq)

	expectedInjectedTx := types.InjectedTx{
		Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
	}
	expectedInjectedTxBytes, err := expectedInjectedTx.Marshal()
	s.Require().NoError(err)

	s.Require().Equal(
		append([][]byte{expectedInjectedTxBytes}, selectedTxs...),
		res.Txs,
		"expected the pseudo-tx followed by the selected transactions",
	)
}

func (s *ProposalHandlerTestSuite) TestPrepareProposalUsesEncodedTxSize() {
	injectedTx := types.InjectedTx{
		Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
	}
	injectedTxBytes, err := injectedTx.Marshal()
	s.Require().NoError(err)

	allTxs := append([][]byte{injectedTxBytes}, txsVector("tx1", "tx2")...)
	allTxsSize := cmttypes.ComputeProtoSizeForTxs(cmttypes.ToTxs(allTxs))

	tests := []struct {
		name        string
		maxTxBytes  int64
		expectedTxs [][]byte
	}{
		{
			name:        "all txs fit",
			maxTxBytes:  allTxsSize,
			expectedTxs: allTxs,
		},
		{
			name:        "last tx does not fit",
			maxTxBytes:  allTxsSize - 1,
			expectedTxs: allTxs[:2],
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			req := &cmtabci.RequestPrepareProposal{
				Height:     101,
				Txs:        txsVector("tx1", "tx2"),
				MaxTxBytes: test.maxTxBytes,
			}

			subHandler := newMockProposalHandler()
			subHandler.prepareProposalHandler.On(
				"call",
				mock.Anything,
				req,
			).Return(
				&cmtabci.ResponsePrepareProposal{
					Txs: append([][]byte{[]byte("pseudoTx1")}, req.Txs...),
				},
				nil,
			)

			s.handler = &ProposalHandler{
				logger: s.logger,
				subHandlers: map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				},
				txSelector: passThroughTxSelector{},
			}

			res, err := s.handler.PrepareProposalHandler()(s.ctx, req)
			s.Require().NoError(err)
			s.Require().Equal(test.expectedTxs, res.Txs)
		})
	}
}

func (s *ProposalHandlerTestSuite) TestProcessProposal() {
	marshalInjectedTx := func(injectedTx types.InjectedTx) []byte {
		injectedTxBytes, err := injectedTx.Marshal()
		s.Require().NoError(err)
		return injectedTxBytes
	}

	extractInjectedTxPart := func(
		injectedTxBytes []byte,
		part VoteExtensionPart,
	) []byte {
		var injectedTx types.InjectedTx
		err := injectedTx.Unmarshal(injectedTxBytes)
		s.Require().NoError(err)
		return injectedTx.Parts[uint32(part)]
	}

	tests := []struct {
		name              string
		subHandlersFn     func() map[VoteExtensionPart]IProposalHandler
		reqHeight         int64
		reqTxsFn          func() [][]byte
		expectedRes       *cmtabci.ResponseProcessProposal
		subHandlersCalled map[VoteExtensionPart]bool // true if expected to be called, false otherwise
		errContains       string
	}{
		{
			name:          "vote extensions not enabled",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler { return nil },
			// Vote extensions become enabled at height 100. However, the proposal
			// handler looks at the vote extensions from the previous block, so
			// from the handler's perspective, they are not enabled yet. The proposal
			// handler becomes fully functional at height 101.
			reqHeight: 100,
			reqTxsFn:  func() [][]byte { return txsVector("tx1", "tx2") },
			expectedRes: &cmtabci.ResponseProcessProposal{
				Status: cmtabci.ResponseProcessProposal_ACCEPT,
			},
			subHandlersCalled: nil,
			errContains:       "",
		},
		{
			name:              "no txs in the request",
			subHandlersFn:     func() map[VoteExtensionPart]IProposalHandler { return nil },
			reqHeight:         101,
			reqTxsFn:          func() [][]byte { return txsVector() },
			expectedRes:       nil,
			subHandlersCalled: nil,
			errContains:       "empty proposal",
		},
		{
			name:              "non-unmarshalable injected tx",
			subHandlersFn:     func() map[VoteExtensionPart]IProposalHandler { return nil },
			reqHeight:         101,
			reqTxsFn:          func() [][]byte { return txsVector("corrupted") },
			expectedRes:       nil,
			subHandlersCalled: nil,
			errContains:       "failed to unmarshal injected tx",
		},
		{
			name:          "empty-parts injected tx",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler { return nil },
			reqHeight:     101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{Parts: map[uint32][]byte{}},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes:       nil,
			subHandlersCalled: nil,
			errContains:       "injected tx has no parts",
		},
		{
			name:          "nil-parts injected tx",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler { return nil },
			reqHeight:     101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{Parts: nil},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes:       nil,
			subHandlersCalled: nil,
			errContains:       "injected tx has no parts",
		},
		{
			name:          "no sub-handlers",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler { return nil },
			reqHeight:     101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes:       nil,
			subHandlersCalled: nil,
			errContains:       "unknown injected tx part",
		},
		{
			name: "single sub-handler - unknown injected tx part",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{2: []byte("pseudoTx2")},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: nil,
			subHandlersCalled: map[VoteExtensionPart]bool{
				VoteExtensionPart(1): false,
			},
			errContains: "unknown injected tx part",
		},
		{
			name: "single sub-handler returning error",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					nil, fmt.Errorf("sub-handler error"),
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: nil,
			subHandlersCalled: map[VoteExtensionPart]bool{
				VoteExtensionPart(1): true,
			},
			errContains: "sub-handler failed to process injected tx part",
		},
		{
			name: "single sub-handler rejecting injected tx part",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_REJECT,
					}, nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: nil,
			subHandlersCalled: map[VoteExtensionPart]bool{
				VoteExtensionPart(1): true,
			},
			errContains: "sub-handler rejected injected tx part",
		},
		{
			name: "single sub-handler accepting injected tx part",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler := newMockProposalHandler()

				subHandler.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{1: []byte("pseudoTx1")},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: &cmtabci.ResponseProcessProposal{
				Status: cmtabci.ResponseProcessProposal_ACCEPT,
			},
			subHandlersCalled: map[VoteExtensionPart]bool{
				VoteExtensionPart(1): true,
			},
			errContains: "",
		},
		{
			name: "multiple sub-handlers - unknown injected tx part",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				subHandler2.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{3: []byte("pseudoTx3")},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: nil,
			subHandlersCalled: map[VoteExtensionPart]bool{
				VoteExtensionPart(1): false,
				VoteExtensionPart(2): false,
			},
			errContains: "unknown injected tx part",
		},
		{
			name: "multiple sub-handlers - one returning error",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				subHandler2.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					nil, fmt.Errorf("sub-handler 2 error"),
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{
									1: []byte("pseudoTx1"),
									2: []byte("pseudoTx2"),
								},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: nil,
			subHandlersCalled: map[VoteExtensionPart]bool{
				// Sub-handler 2 should be always called but whether
				// sub-handler 1 is called depends on the order of the
				// iteration over the map. If sub-handler 2 is called first,
				// error will be returned before calling sub-handler 1. That
				// said, we cannot determine whether sub-handler 1 will be
				// called or not.
				VoteExtensionPart(2): true,
			},
			errContains: "sub-handler failed to process injected tx part",
		},
		{
			name: "multiple sub-handlers - one rejecting injected tx part",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				subHandler2.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_REJECT,
					}, nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{
									1: []byte("pseudoTx1"),
									2: []byte("pseudoTx2"),
								},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: nil,
			subHandlersCalled: map[VoteExtensionPart]bool{
				// Sub-handler 2 should be always called but whether
				// sub-handler 1 is called depends on the order of the
				// iteration over the map. If sub-handler 2 is called first,
				// error will be returned before calling sub-handler 1. That
				// said, we cannot determine whether sub-handler 1 will be
				// called or not.
				VoteExtensionPart(2): true,
			},
			errContains: "sub-handler rejected injected tx part",
		},
		{
			name: "multiple sub-handlers accepting injected tx parts",
			subHandlersFn: func() map[VoteExtensionPart]IProposalHandler {
				subHandler1 := newMockProposalHandler()
				subHandler2 := newMockProposalHandler()

				subHandler1.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				subHandler2.processProposalHandler.On(
					"call",
					mock.Anything,
					mock.Anything,
				).Return(
					&cmtabci.ResponseProcessProposal{
						Status: cmtabci.ResponseProcessProposal_ACCEPT,
					}, nil,
				)

				return map[VoteExtensionPart]IProposalHandler{
					VoteExtensionPart(1): subHandler1,
					VoteExtensionPart(2): subHandler2,
				}
			},
			reqHeight: 101,
			reqTxsFn: func() [][]byte {
				return append(
					[][]byte{
						marshalInjectedTx(
							types.InjectedTx{
								Parts: map[uint32][]byte{
									1: []byte("pseudoTx1"),
									2: []byte("pseudoTx2"),
								},
							},
						),
					},
					txsVector("tx1", "tx2")...,
				)
			},
			expectedRes: &cmtabci.ResponseProcessProposal{
				Status: cmtabci.ResponseProcessProposal_ACCEPT,
			},
			subHandlersCalled: map[VoteExtensionPart]bool{
				VoteExtensionPart(1): true,
				VoteExtensionPart(2): true,
			},
			errContains: "",
		},
	}

	for _, test := range tests {
		s.Run(test.name, func() {
			s.SetupTest()

			now := time.Now()

			req := &cmtabci.RequestProcessProposal{
				Txs:                test.reqTxsFn(),
				ProposedLastCommit: cmtabci.CommitInfo{},
				Misbehavior:        []cmtabci.Misbehavior{},
				Hash:               []byte("hash"),
				Height:             test.reqHeight,
				Time:               now,
				NextValidatorsHash: []byte("nextValidatorsHash"),
				ProposerAddress:    []byte("proposerAddress"),
			}

			subHandlers := test.subHandlersFn()

			s.handler = &ProposalHandler{
				logger:      s.logger,
				subHandlers: subHandlers,
			}

			res, err := s.handler.ProcessProposalHandler()(s.ctx, req)

			// Make sure sub-handlers calls were as expected.
			for part, expected := range test.subHandlersCalled {
				subHandler, ok := subHandlers[part]
				s.Require().True(ok)

				fn := subHandler.(*mockProposalHandler).processProposalHandler

				if expected {
					subTxs := req.Txs
					if len(req.Txs) > 0 {
						subTxs = append(
							[][]byte{
								extractInjectedTxPart(
									req.Txs[0],
									part,
								),
							}, req.Txs[1:]...,
						)
					}

					fn.AssertCalled(
						s.T(),
						"call",
						s.ctx,
						&cmtabci.RequestProcessProposal{
							Txs:                subTxs,
							ProposedLastCommit: cmtabci.CommitInfo{},
							Misbehavior:        []cmtabci.Misbehavior{},
							Hash:               []byte("hash"),
							Height:             test.reqHeight,
							Time:               now,
							NextValidatorsHash: []byte("nextValidatorsHash"),
							ProposerAddress:    []byte("proposerAddress"),
						},
					)
				} else {
					fn.AssertNotCalled(
						s.T(),
						"call",
						mock.Anything,
						mock.Anything,
					)
				}
			}

			if len(test.errContains) == 0 {
				s.Require().NoError(err, "expected no error")
			} else {
				// ErrorContains checks if the error is non-nil so no need
				// for an explicit check here.
				s.Require().ErrorContains(
					err,
					test.errContains,
					"expected different error message",
				)
			}

			s.Require().Equal(
				test.expectedRes,
				res,
				"expected different response",
			)
		})
	}
}

func txsVector(txs ...string) [][]byte {
	res := make([][]byte, 0)

	for _, tx := range txs {
		res = append(res, []byte(tx))
	}

	return res
}

type passThroughTxSelector struct{}

func (passThroughTxSelector) Select(_ sdk.Context, txs [][]byte) [][]byte {
	return txs
}

type fixedTxSelector struct {
	txs [][]byte
}

func (f fixedTxSelector) Select(sdk.Context, [][]byte) [][]byte {
	return f.txs
}

type mockPrepareProposalHandler struct {
	mock.Mock
}

func (mpph *mockPrepareProposalHandler) call(
	ctx sdk.Context,
	req *cmtabci.RequestPrepareProposal,
) (*cmtabci.ResponsePrepareProposal, error) {
	args := mpph.Called(ctx, req)

	if res := args.Get(0); res != nil {
		return res.(*cmtabci.ResponsePrepareProposal), args.Error(1)
	}

	return nil, args.Error(1)
}

type mockProcessProposalHandler struct {
	mock.Mock
}

func (mpph *mockProcessProposalHandler) call(
	ctx sdk.Context,
	req *cmtabci.RequestProcessProposal,
) (*cmtabci.ResponseProcessProposal, error) {
	args := mpph.Called(ctx, req)

	if res := args.Get(0); res != nil {
		return res.(*cmtabci.ResponseProcessProposal), args.Error(1)
	}

	return nil, args.Error(1)
}

type mockProposalHandler struct {
	prepareProposalHandler *mockPrepareProposalHandler
	processProposalHandler *mockProcessProposalHandler
}

func newMockProposalHandler() *mockProposalHandler {
	return &mockProposalHandler{
		prepareProposalHandler: &mockPrepareProposalHandler{},
		processProposalHandler: &mockProcessProposalHandler{},
	}
}

func (mph *mockProposalHandler) PrepareProposalHandler() sdk.PrepareProposalHandler {
	return mph.prepareProposalHandler.call
}

func (mph *mockProposalHandler) ProcessProposalHandler() sdk.ProcessProposalHandler {
	return mph.processProposalHandler.call
}
