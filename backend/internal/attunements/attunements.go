package attunements

// An attunement is granted by the last quest of a chain. Each faction has its own chain.
type attunement struct {
	Key      string
	MinLevel int
	Chains   [][]int
}

// Only raids open on Forever are tracked. Molten Core, Blackwing Lair and Naxxramas get an
// entry once their raids open and their quest ids are checked against the live
// completed-quests endpoint: Forever sometimes uses its own quest ids.
//
// The Horde chain was checked against the guild's characters. The Alliance chain is
// Classic's; the guild has no Alliance character to check it against.
//
// Characters below 60 are already partway through the chain, so the minimum level is 55.
var tracked = []attunement{
	{
		Key:      "onyxia",
		MinLevel: 55,
		Chains: [][]int{
			{4903, 4941, 4974, 6566, 6567, 6568, 6569, 6570, 6582, 6583, 6584, 6585, 6601, 6602},
			{4182, 4183, 4184, 4185, 4186, 4223, 4224, 4241, 4242, 4264, 4282, 4322, 6402, 6403, 6501, 6502},
		},
	},
}

type progress struct {
	CompletedSteps int
	TotalSteps     int
	Attuned        bool
}

// progressOf counts completed quests rather than the position in the chain: some steps,
// such as the Horde's four Test of Skulls quests, can be done in any order. The chain with
// the most completed quests is the character's. The last quest of either chain attunes
// the character whatever else the list shows. It returns false when no quest of any chain
// has been completed.
func progressOf(a attunement, completed map[int]bool) (progress, bool) {
	var best progress
	for _, chain := range a.Chains {
		if completed[chain[len(chain)-1]] {
			return progress{CompletedSteps: len(chain), TotalSteps: len(chain), Attuned: true}, true
		}
		count := 0
		for _, id := range chain {
			if completed[id] {
				count++
			}
		}
		if count > best.CompletedSteps {
			best = progress{CompletedSteps: count, TotalSteps: len(chain)}
		}
	}
	return best, best.CompletedSteps > 0
}
