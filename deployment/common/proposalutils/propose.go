package proposalutils

import (
	"fmt"
	"time"

	mapset "github.com/deckarep/golang-set/v2"
	"github.com/ethereum/go-ethereum/common"
	"github.com/smartcontractkit/ccip-owner-contracts/pkg/gethwrappers"
	"github.com/smartcontractkit/ccip-owner-contracts/pkg/proposal/mcms"
	mcmslib "github.com/smartcontractkit/mcms"
	mcmsTypes "github.com/smartcontractkit/mcms/types"
)

func buildProposalMetadata(
	chainSelectors []uint64,
	proposerMcmsesPerChain map[uint64]*gethwrappers.ManyChainMultiSig,
) (map[mcmsTypes.ChainSelector]mcmsTypes.ChainMetadata, error) {
	metaDataPerChain := make(map[mcmsTypes.ChainSelector]mcmsTypes.ChainMetadata)
	for _, selector := range chainSelectors {
		proposerMcms, ok := proposerMcmsesPerChain[selector]
		if !ok {
			return nil, fmt.Errorf("missing proposer mcm for chain %d", selector)
		}
		chainId := mcms.ChainIdentifier(selector)
		opCount, err := proposerMcms.GetOpCount(nil)
		if err != nil {
			return nil, fmt.Errorf("failed to get op count for chain %d: %w", selector, err)
		}
		metaDataPerChain[mcmsTypes.ChainSelector(chainId)] = mcmsTypes.ChainMetadata{
			StartingOpCount: opCount.Uint64(),
			MCMAddress:      proposerMcms.Address().String(),
		}
	}
	return metaDataPerChain, nil
}

// BuildProposalFromBatches given batches of operations, we build the metadata and timelock addresses of those ops.
// We then return a proposal that can be executed and signed
func BuildProposalFromBatches(
	timelocksPerChain map[uint64]common.Address,
	proposerMcmsesPerChain map[uint64]*gethwrappers.ManyChainMultiSig,
	batches []mcmsTypes.BatchOperation,
	description string,
	minDelay time.Duration,
) (*mcmslib.TimelockProposal, error) {
	if len(batches) == 0 {
		return nil, fmt.Errorf("no operations in batch")
	}

	chains := mapset.NewSet[uint64]()
	for _, op := range batches {
		chains.Add(uint64(op.ChainSelector))
	}

	mcmsMd, err := buildProposalMetadata(chains.ToSlice(), proposerMcmsesPerChain)
	if err != nil {
		return nil, err
	}

	tlsPerChainId := make(map[mcmsTypes.ChainSelector]string)
	for chainId, tl := range timelocksPerChain {
		tlsPerChainId[mcmsTypes.ChainSelector(chainId)] = tl.String()
	}
	delay, err := mcmsTypes.ParseDuration(minDelay.String())
	if err != nil {
		return nil, err

	}
	proposal := mcmslib.NewTimelockProposalBuilder()
	proposal.
		SetVersion("1").
		SetValidUntil(2004259681).
		SetChainMetadata(mcmsMd).
		SetTimelockAddresses(tlsPerChainId).
		SetDescription(description).
		SetOperations(batches).
		SetAction(mcmsTypes.TimelockActionSchedule).
		SetDelay(delay)

	return proposal.Build()
}
