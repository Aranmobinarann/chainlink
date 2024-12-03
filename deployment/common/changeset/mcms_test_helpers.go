package changeset

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"testing"

	"github.com/ethereum/go-ethereum/accounts/abi/bind"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/smartcontractkit/ccip-owner-contracts/pkg/config"
	owner_helpers "github.com/smartcontractkit/ccip-owner-contracts/pkg/gethwrappers"
	"github.com/smartcontractkit/mcms/sdk"
	"github.com/smartcontractkit/mcms/sdk/evm"
	"github.com/smartcontractkit/mcms/types"

	chainsel "github.com/smartcontractkit/chain-selectors"
	"github.com/smartcontractkit/mcms"
	"github.com/stretchr/testify/require"

	"github.com/smartcontractkit/chainlink/deployment"
)

var (
	// TestXXXMCMSSigner is a throwaway private key used for signing MCMS proposals.
	// in tests.
	TestXXXMCMSSigner *ecdsa.PrivateKey
)

func init() {
	key, err := crypto.GenerateKey()
	if err != nil {
		panic(err)
	}
	TestXXXMCMSSigner = key
}

func SingleGroupMCMS(t *testing.T) config.Config {
	publicKey := TestXXXMCMSSigner.Public().(*ecdsa.PublicKey)
	// Convert the public key to an Ethereum address
	address := crypto.PubkeyToAddress(*publicKey)
	c, err := config.NewConfig(1, []common.Address{address}, []config.Config{})
	require.NoError(t, err)
	return *c
}

func SignProposal(t *testing.T, env deployment.Environment, proposal *mcms.TimelockProposal) (signedProposal *mcms.Proposal) {
	mcmProposal, err := proposal.Convert()
	require.NoError(t, err)
	inspectors := make(map[types.ChainSelector]sdk.Inspector)
	for _, chain := range env.Chains {
		chainselc, exists := chainsel.ChainBySelector(chain.Selector)
		require.True(t, exists)
		chainSel := types.ChainSelector(chainselc.Selector)
		inspectors[chainSel] = evm.NewInspector(chain.Client)
	}

	signable, err := mcms.NewSignable(&mcmProposal, inspectors)
	signer := mcms.NewPrivateKeySigner(TestXXXMCMSSigner)
	signature, err := signable.Sign(signer)
	proposal.AppendSignature(signature)
	require.NoError(t, err)

	require.NoError(t, proposal.Validate())
	return &mcmProposal
}

func ExecuteProposal(t *testing.T,
	env deployment.Environment,
	executor *mcms.Executor,
	timelock *owner_helpers.RBACTimelock,
	sel uint64) {
	t.Log("Executing proposal on chain", sel)
	// Set the root.
	tx, err2 := executor.SetRootOnChain(env.Chains[sel].Client, env.Chains[sel].DeployerKey, mcms.ChainIdentifier(sel))
	if err2 != nil {
		require.NoError(t, deployment.MaybeDataErr(err2))
	}
	_, err2 = env.Chains[sel].Confirm(tx)
	require.NoError(t, err2)

	// TODO: This sort of helper probably should move to the MCMS lib.
	// Execute all the transactions in the proposal which are for this chain.
	for _, chainOp := range executor.Operations[mcms.ChainIdentifier(sel)] {
		for idx, op := range executor.ChainAgnosticOps {
			if bytes.Equal(op.Data, chainOp.Data) && op.To == chainOp.To {
				opTx, err3 := executor.ExecuteOnChain(env.Chains[sel].Client, env.Chains[sel].DeployerKey, idx)
				require.NoError(t, err3)
				block, err3 := env.Chains[sel].Confirm(opTx)
				require.NoError(t, err3)
				t.Log("executed", chainOp)
				it, err3 := timelock.FilterCallScheduled(&bind.FilterOpts{
					Start:   block,
					End:     &block,
					Context: context.Background(),
				}, nil, nil)
				require.NoError(t, err3)
				var calls []owner_helpers.RBACTimelockCall
				var pred, salt [32]byte
				for it.Next() {
					// Note these are the same for the whole batch, can overwrite
					pred = it.Event.Predecessor
					salt = it.Event.Salt
					t.Log("scheduled", it.Event)
					calls = append(calls, owner_helpers.RBACTimelockCall{
						Target: it.Event.Target,
						Data:   it.Event.Data,
						Value:  it.Event.Value,
					})
				}
				tx, err := timelock.ExecuteBatch(
					env.Chains[sel].DeployerKey, calls, pred, salt)
				require.NoError(t, err)
				_, err = env.Chains[sel].Confirm(tx)
				require.NoError(t, err)
			}
		}
	}
}
