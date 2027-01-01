// Jewelcrafting and Inscription are left out until Forever adds them.
export const primaryProfessions = [
  'Alchemy',
  'Blacksmithing',
  'Enchanting',
  'Engineering',
  'Herbalism',
  'Leatherworking',
  'Mining',
  'Skinning',
  'Tailoring',
] as const

export const craftingProfessions = [
  'Alchemy',
  'Blacksmithing',
  'Enchanting',
  'Engineering',
  'Leatherworking',
  'Tailoring',
] as const

export const gatheringProfessions = ['Herbalism', 'Mining', 'Skinning'] as const

export const secondaryProfessions =['Cooking', 'Fishing', 'First Aid'] as const

export type PrimaryProfession = (typeof primaryProfessions)[number]

// specializations and parentSpecializations mirror the maps of the same names in
// backend/internal/professions/specialization.go, which is the source of truth.
const specializations: Partial<Record<string, readonly string[]>> = {
  Blacksmithing: ['Armorsmith', 'Weaponsmith', 'Axesmith', 'Hammersmith', 'Swordsmith'],
  Engineering: ['Gnomish', 'Goblin'],
  Leatherworking: ['Dragonscale', 'Elemental', 'Tribal'],
}

const parentSpecializations: Partial<Record<string, string>> = {
  Axesmith: 'Weaponsmith',
  Hammersmith: 'Weaponsmith',
  Swordsmith: 'Weaponsmith',
}

export function specializationsOf(profession: string): readonly string[] {
  return specializations[profession] ?? []
}

// The specialization a character holds, followed by the one it is a kind of.
export function impliedSpecializations(held: string): string[] {
  const parent = parentSpecializations[held]
  return parent ? [held, parent] : [held]
}

export function hasSpecialization(held: string | null, wanted: string): boolean {
  return held !== null && impliedSpecializations(held).includes(wanted)
}

export function isPrimaryProfession(name: string): name is PrimaryProfession {
  return (primaryProfessions as readonly string[]).includes(name)
}

export function isSecondaryProfession(name: string): boolean {
  return (secondaryProfessions as readonly string[]).includes(name)
}
