import type { CharacterAttunement } from '../../types/roster'
import styles from './AttunementBadges.module.css'

const raidNames: Record<string, { short: string; full: string }> = {
  onyxia: { short: 'Ony', full: "Onyxia's Lair" },
}

function describe({ attunement, completedSteps, totalSteps, attunedAt }: CharacterAttunement) {
  const raid = raidNames[attunement] ?? { short: attunement, full: attunement }
  if (attunedAt !== null) {
    return { visible: raid.short, full: `${raid.full}: attuned`, attuned: true }
  }
  return {
    visible: `${raid.short} ${completedSteps}/${totalSteps}`,
    full: `${raid.full}: ${completedSteps} of ${totalSteps} attunement quests done`,
    attuned: false,
  }
}

interface AttunementBadgesProps {
  attunements: CharacterAttunement[]
}

export function AttunementBadges({ attunements }: AttunementBadgesProps) {
  if (attunements.length === 0) return null
  return (
    <ul className={styles.badges} aria-label="Raid attunements">
      {attunements.map((attunement) => {
        const { visible, full, attuned } = describe(attunement)
        return (
          <li
            key={attunement.attunement}
            className={`${styles.badge} ${attuned ? styles.attuned : styles.inProgress}`}
            title={full}
          >
            <span aria-hidden="true">{visible}</span>
            <span className={styles.visuallyHidden}>{full}</span>
          </li>
        )
      })}
    </ul>
  )
}
