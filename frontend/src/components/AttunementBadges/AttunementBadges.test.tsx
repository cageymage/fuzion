import { render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AttunementBadges } from './AttunementBadges'

describe('AttunementBadges', () => {
  it('should show the short raid name with the full name as its tooltip when the character is attuned', () => {
    render(
      <AttunementBadges
        attunements={[{ attunement: 'onyxia', completedSteps: 14, totalSteps: 14, attunedAt: '2026-12-10T12:00:00Z' }]}
      />,
    )

    const badge = within(screen.getByRole('list', { name: 'Raid attunements' })).getByRole('listitem')
    expect(badge).toHaveTextContent("Onyxia's Lair: attuned")
    expect(badge).toHaveAttribute('title', "Onyxia's Lair: attuned")
    expect(screen.getByText('Ony')).toBeInTheDocument()
  })

  it('should show the completed quest count when the character is partway through the chain', () => {
    render(<AttunementBadges attunements={[{ attunement: 'onyxia', completedSteps: 11, totalSteps: 14, attunedAt: null }]} />)

    expect(screen.getByText('Ony 11/14')).toBeInTheDocument()
    expect(screen.getByRole('listitem')).toHaveAttribute('title', "Onyxia's Lair: 11 of 14 attunement quests done")
  })

  it('should render nothing when the character has no attunements', () => {
    const { container } = render(<AttunementBadges attunements={[]} />)

    expect(container).toBeEmptyDOMElement()
  })
})
