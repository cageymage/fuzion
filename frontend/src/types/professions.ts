export interface ProfessionCharacter {
  id: string
  name: string
  secondaryName: string
  class: string
}

export type SpecializationSource = 'blizzard' | 'quest' | 'manual'

export interface ProfessionEntry {
  id: string
  profession: string
  skillLevel: number
  specialization: string | null
  // A 'blizzard' specialization cannot be changed by hand; a 'quest' one can. 'manual' with
  // no specialization means someone chose none.
  specializationSource: SpecializationSource | null
  character: ProfessionCharacter
}

export interface Recipe {
  id: number
  name: string
  profession: string
  characters: ProfessionCharacter[]
}
