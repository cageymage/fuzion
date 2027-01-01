import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { server } from '../../mocks/server'
import { renderWithProviders } from '../../testUtils'
import type { Character, CharacterProfession } from '../../types/roster'
import { Roster } from './Roster'

const officer = { id: 'user-1', username: 'Officer', avatarUrl: null, isOfficer: true }
const member = { id: 'user-2', username: 'Member', avatarUrl: null, isOfficer: false }

const ragnok: Character = {
  id: 'char-1',
  name: 'Ragnok',
  secondaryName: 'Ironhide',
  realm: 'Emberreach',
  class: 'Warrior',
  spec: 'Protection',
  role: 'tank',
  spec2: null,
  role2: null,
  isMain: true,
  rank: null,
  rankOrder: null,
  raidTeam: 'Team Alpha',
  race: null,
  level: null,
  faction: null,
  gender: null,
  createdAt: '2026-01-01T00:00:00.000Z',
  professions: [],
  attunements: [],
}

const selene: Character = {
  ...ragnok,
  id: 'char-2',
  name: 'Selene',
  secondaryName: 'Dawnsong',
  class: 'Priest',
  spec: 'Holy',
  role: 'healer',
  spec2: 'Shadow',
  role2: 'dps',
}

const zaldrix: Character = {
  ...ragnok,
  id: 'char-3',
  name: 'Zaldrix',
  secondaryName: 'Nightfall',
  class: 'Warlock',
  spec: 'Affliction',
  role: 'dps',
  isMain: false,
  rank: null,
  rankOrder: null,
  raidTeam: null,
}

const smithing: CharacterProfession = {
  id: 'smith-row',
  profession: 'Blacksmithing',
  skillLevel: 300,
  specialization: null,
  specializationSource: null,
}

function signInAs(user: typeof officer) {
  server.use(http.get('/api/auth/me', () => HttpResponse.json(user)))
}

interface RosterCalls {
  created: unknown[]
  updated: { id: string; body: unknown }[]
  deleted: string[]
}

function serveRoster(initial: Character[]) {
  let characters = initial
  const calls: RosterCalls = { created: [], updated: [], deleted: [] }
  server.use(
    http.get('/api/roster', () => HttpResponse.json(characters)),
    http.post('/api/roster', async ({ request }) => {
      calls.created.push(await request.json())
      const created: Character = { ...zaldrix, id: 'char-new', name: 'Aeliana', secondaryName: 'Stormwind', isMain: true }
      characters = [...characters, created]
      return HttpResponse.json(created, { status: 201 })
    }),
    http.patch('/api/roster/:id', async ({ request, params }) => {
      calls.updated.push({ id: String(params.id), body: await request.json() })
      return HttpResponse.json(characters.find((character) => character.id === params.id))
    }),
    http.delete('/api/roster/:id', ({ params }) => {
      calls.deleted.push(String(params.id))
      characters = characters.filter((character) => character.id !== params.id)
      return new HttpResponse(null, { status: 204 })
    }),
  )
  return calls
}

async function openAddDialog(user: ReturnType<typeof userEvent.setup>) {
  await user.click(await screen.findByRole('button', { name: 'Add character' }))
  return within(screen.getByRole('dialog', { name: 'Add character' }))
}

async function openEditDialog(user: ReturnType<typeof userEvent.setup>, name: string) {
  await user.click(await screen.findByRole('button', { name: `Edit ${name}` }))
  return within(screen.getByRole('dialog', { name: `Edit ${name}` }))
}

describe('Roster management', () => {
  it('should show Add and row actions when the user is an officer', async () => {
    signInAs(officer)
    serveRoster([ragnok])

    renderWithProviders(<Roster />)

    expect(await screen.findByRole('button', { name: 'Add character' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Edit Ragnok' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Delete Ragnok' })).toBeInTheDocument()
  })

  it('should hide Add and row actions when the user is a member', async () => {
    signInAs(member)
    serveRoster([ragnok])

    renderWithProviders(<Roster />)

    await screen.findByText('Ragnok Ironhide')
    expect(screen.queryByRole('button', { name: 'Add character' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit Ragnok' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Delete Ragnok' })).not.toBeInTheDocument()
    expect(screen.queryByRole('columnheader', { name: 'Actions' })).not.toBeInTheDocument()
  })

  it('should hide Add and row actions when the visitor is anonymous', async () => {
    serveRoster([ragnok])

    renderWithProviders(<Roster />)

    await screen.findByText('Ragnok Ironhide')
    expect(screen.queryByRole('button', { name: 'Add character' })).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Edit Ragnok' })).not.toBeInTheDocument()
  })

  it('should let an officer edit an alt', async () => {
    signInAs(officer)
    serveRoster([ragnok, zaldrix])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    await screen.findByText('Ragnok Ironhide')

    await user.click(screen.getByRole('button', { name: 'Edit Zaldrix' }))

    expect(screen.getByRole('dialog', { name: 'Edit Zaldrix' })).toBeInTheDocument()
  })


  it('should show an error message when the roster cannot be loaded', async () => {
    signInAs(officer)
    server.use(http.get('/api/roster', () => new HttpResponse(null, { status: 500 })))

    renderWithProviders(<Roster />)

    expect(await screen.findByText('The roster could not be loaded.')).toBeInTheDocument()
  })

  it('should offer only the specs of the chosen class when an officer picks a class', async () => {
    signInAs(officer)
    serveRoster([])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Priest')

    const specOptions = within(dialog.getByRole('combobox', { name: 'Spec' }))
      .getAllByRole('option')
      .map((option) => option.textContent)
    expect(specOptions).toEqual(['Select spec', 'Discipline', 'Holy', 'Shadow'])
  })

  it('should reset the spec choice when an officer changes the class', async () => {
    signInAs(officer)
    serveRoster([ragnok])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')
    expect(dialog.getByRole('combobox', { name: 'Spec' })).toHaveValue('Protection')

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Mage')

    expect(dialog.getByRole('combobox', { name: 'Spec' })).toHaveValue('')
  })

  it('should ask for a second role when an officer picks a second spec', async () => {
    signInAs(officer)
    serveRoster([])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Rogue')
    expect(dialog.queryByRole('combobox', { name: 'Second role' })).not.toBeInTheDocument()

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Second spec' }), 'Combat')

    expect(dialog.getByRole('combobox', { name: 'Second role' })).toBeInTheDocument()
  })

  it('should send the new character and show it in the list when an officer submits the add form', async () => {
    signInAs(officer)
    const calls = serveRoster([ragnok])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)

    await user.type(dialog.getByLabelText('Name'), 'Aeliana')
    await user.type(dialog.getByLabelText('Secondary name'), 'Stormwind')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Priest')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Spec' }), 'Holy')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Role' }), 'healer')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    expect(await screen.findByText('Aeliana Stormwind')).toBeInTheDocument()
    expect(calls.created).toEqual([
      {
        name: 'Aeliana',
        secondaryName: 'Stormwind',
        class: 'Priest',
        spec: 'Holy',
        role: 'healer',
        isMain: true,
      },
    ])
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('should post the race and level when an officer fills them in on the add dialog', async () => {
    signInAs(officer)
    const calls = serveRoster([])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)

    await user.type(dialog.getByLabelText('Name'), 'Aeliana')
    await user.type(dialog.getByLabelText('Secondary name'), 'Stormwind')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Race' }), 'Skyborne (High Order)')
    await user.type(dialog.getByRole('spinbutton', { name: 'Level' }), '12')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Mage')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Spec' }), 'Frost')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await screen.findByText('Aeliana Stormwind')
    expect(calls.created).toEqual([
      {
        name: 'Aeliana',
        secondaryName: 'Stormwind',
        class: 'Mage',
        spec: 'Frost',
        role: 'dps',
        isMain: true,
        race: 'Skyborne (High Order)',
        level: 12,
      },
    ])
  })

  it('should show the server message and keep the dialog open when the API rejects a new character with 400', async () => {
    signInAs(officer)
    serveRoster([])
    server.use(
      http.post('/api/roster', () =>
        HttpResponse.json({ error: 'name: must be between 2 and 12 characters' }, { status: 400 }),
      ),
    )
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)
    await user.type(dialog.getByLabelText('Name'), 'A')
    await user.type(dialog.getByLabelText('Secondary name'), 'Stormwind')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Priest')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Spec' }), 'Holy')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    expect(await dialog.findByRole('alert')).toHaveTextContent('name: must be between 2 and 12 characters')
    expect(screen.getByRole('dialog', { name: 'Add character' })).toBeInTheDocument()
  })

  it('should show a duplicate message when the API returns 409', async () => {
    signInAs(officer)
    serveRoster([ragnok])
    server.use(
      http.post('/api/roster', () =>
        HttpResponse.json(
          { error: 'character with this name and secondary name already exists' },
          { status: 409 },
        ),
      ),
    )
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)
    await user.type(dialog.getByLabelText('Name'), 'Ragnok')
    await user.type(dialog.getByLabelText('Secondary name'), 'Ironhide')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Warrior')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Spec' }), 'Protection')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    expect(await dialog.findByRole('alert')).toHaveTextContent(
      'character with this name and secondary name already exists',
    )
  })

  it('should send only the changed fields when an officer edits a character', async () => {
    signInAs(officer)
    const calls = serveRoster([ragnok, selene])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')

    await user.clear(dialog.getByLabelText('Raid team'))
    await user.type(dialog.getByLabelText('Raid team'), 'Team Beta')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitForDialogToClose()
    expect(calls.updated).toEqual([{ id: 'char-1', body: { raidTeam: 'Team Beta' } }])
  })

  it('should send the second spec and role when an officer adds a second spec', async () => {
    signInAs(officer)
    const calls = serveRoster([ragnok])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Second spec' }), 'Arms')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Second role' }), 'dps')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitForDialogToClose()
    expect(calls.updated).toEqual([{ id: 'char-1', body: { spec2: 'Arms', role2: 'dps' } }])
  })

  it('should send empty strings for the second spec and role when an officer removes the second spec', async () => {
    signInAs(officer)
    const calls = serveRoster([selene])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Selene')

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Second spec' }), 'None')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitForDialogToClose()
    expect(calls.updated).toEqual([{ id: 'char-2', body: { spec2: '', role2: '' } }])
  })

  it('should send the chosen professions when an officer adds a character', async () => {
    signInAs(officer)
    const calls = serveRoster([])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)

    await user.type(dialog.getByLabelText('Name'), 'Aeliana')
    await user.type(dialog.getByLabelText('Secondary name'), 'Stormwind')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Priest')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Spec' }), 'Holy')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Primary profession 1' }), 'Mining')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Primary profession 2' }), 'Herbalism')
    await user.click(dialog.getByRole('checkbox', { name: 'Cooking' }))
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitForDialogToClose()
    expect(calls.created).toEqual([
      {
        name: 'Aeliana',
        secondaryName: 'Stormwind',
        class: 'Priest',
        spec: 'Holy',
        role: 'dps',
        isMain: true,
        professions: ['Mining', 'Herbalism', 'Cooking'],
      },
    ])
  })

  it("should prefill the professions when an officer edits a character who already has some", async () => {
    signInAs(officer)
    serveRoster([
      {
        ...ragnok,
        professions: [
          { id: 'mining-row', profession: 'Mining', skillLevel: 300, specialization: null, specializationSource: null },
          { id: 'skinning-row', profession: 'Skinning', skillLevel: 200, specialization: null, specializationSource: null },
          { id: 'fishing-row', profession: 'Fishing', skillLevel: 75, specialization: null, specializationSource: null },
        ],
      },
    ])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)

    const dialog = await openEditDialog(user, 'Ragnok')

    expect(dialog.getByRole('combobox', { name: 'Primary profession 1' })).toHaveValue('Mining')
    expect(dialog.getByRole('combobox', { name: 'Primary profession 2' })).toHaveValue('Skinning')
    expect(dialog.getByRole('checkbox', { name: 'Fishing' })).toBeChecked()
    expect(dialog.getByRole('checkbox', { name: 'Cooking' })).not.toBeChecked()
  })

  it('should not offer the first primary profession in the second dropdown when it is already chosen', async () => {
    signInAs(officer)
    serveRoster([])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Primary profession 1' }), 'Mining')

    const options = within(dialog.getByRole('combobox', { name: 'Primary profession 2' }))
      .getAllByRole('option')
      .map((option) => option.textContent)
    expect(options).toEqual([
      'None',
      'Alchemy',
      'Blacksmithing',
      'Enchanting',
      'Engineering',
      'Herbalism',
      'Leatherworking',
      'Skinning',
      'Tailoring',
    ])
  })

  it('should send no professions when an officer edits a character without changing them', async () => {
    signInAs(officer)
    const calls = serveRoster([{ ...ragnok, professions: [{ id: 'mining-row', profession: 'Mining', skillLevel: 300, specialization: null, specializationSource: null }] }])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')

    await user.clear(dialog.getByLabelText('Raid team'))
    await user.type(dialog.getByLabelText('Raid team'), 'Team Beta')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitForDialogToClose()
    expect(calls.updated).toEqual([{ id: 'char-1', body: { raidTeam: 'Team Beta' } }])
  })

  it('should send the new professions when an officer changes a primary profession', async () => {
    signInAs(officer)
    const calls = serveRoster([{ ...ragnok, professions: [{ id: 'mining-row', profession: 'Mining', skillLevel: 300, specialization: null, specializationSource: null }] }])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Primary profession 1' }), 'Blacksmithing')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitForDialogToClose()
    expect(calls.updated).toEqual([{ id: 'char-1', body: { professions: ['Blacksmithing'] } }])
  })

  it('should remove the character from the list when an officer confirms deletion', async () => {
    signInAs(officer)
    const calls = serveRoster([ragnok, selene])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    await user.click(await screen.findByRole('button', { name: 'Delete Ragnok' }))

    await user.click(
      within(screen.getByRole('dialog', { name: 'Delete Ragnok' })).getByRole('button', { name: 'Delete character' }),
    )

    await waitForDialogToClose()
    expect(screen.queryByText('Ragnok Ironhide')).not.toBeInTheDocument()
    expect(screen.getByText('Selene Dawnsong')).toBeInTheDocument()
    expect(calls.deleted).toEqual(['char-1'])
  })

  it('should keep the character when an officer cancels deletion', async () => {
    signInAs(officer)
    const calls = serveRoster([ragnok])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    await user.click(await screen.findByRole('button', { name: 'Delete Ragnok' }))

    await user.click(
      within(screen.getByRole('dialog', { name: 'Delete Ragnok' })).getByRole('button', { name: 'Cancel' }),
    )

    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    expect(screen.getByText('Ragnok Ironhide')).toBeInTheDocument()
    expect(calls.deleted).toEqual([])
  })
})

async function waitForDialogToClose() {
  await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
}

describe('Roster management main and alt', () => {
  it('should replace the main character checkbox with a rank note when the character has a guild rank', async () => {
    signInAs(officer)
    serveRoster([{ ...ragnok, rank: 'Veteran' }])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)

    const dialog = await openEditDialog(user, 'Ragnok')

    expect(dialog.queryByRole('checkbox', { name: 'Main character' })).not.toBeInTheDocument()
    expect(dialog.getByText('Main or alt follows the guild rank in game (Veteran).')).toBeInTheDocument()
  })

  it('should offer the main character checkbox when the character has no guild rank', async () => {
    signInAs(officer)
    serveRoster([{ ...ragnok, rank: null }])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)

    const dialog = await openEditDialog(user, 'Ragnok')

    expect(dialog.getByRole('checkbox', { name: 'Main character' })).toBeChecked()
  })
})

describe('Roster management unset role', () => {
  it('should show the role as not set when editing a character whose owner has not picked one', async () => {
    signInAs(officer)
    serveRoster([{ ...ragnok, spec: null, role: null }])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)

    const dialog = await openEditDialog(user, 'Ragnok')

    const role = dialog.getByRole('combobox', { name: 'Role' })
    expect(role).toHaveValue('')
    expect(within(role).getAllByRole('option').map((option) => option.textContent)).toEqual([
      'Not set',
      'Tank',
      'Healer',
      'DPS',
    ])
  })

  it('should save only the specialization when an officer changes nothing else', async () => {
    signInAs(officer)
    const calls = serveRoster([{ ...ragnok, professions: [smithing] }])
    const sent: unknown[] = []
    server.use(
      http.patch('/api/professions/:id/specialization', async ({ request, params }) => {
        sent.push({ id: params.id, body: await request.json() })
        return HttpResponse.json({})
      }),
    )
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Blacksmithing specialization' }), 'Armorsmith')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(sent).toEqual([{ id: 'smith-row', body: { specialization: 'Armorsmith' } }])
    expect(calls.updated).toEqual([])
  })

  it('should keep the dialog open with the error when saving the specialization fails', async () => {
    signInAs(officer)
    serveRoster([{ ...ragnok, professions: [smithing] }])
    server.use(
      http.patch('/api/professions/:id/specialization', () =>
        HttpResponse.json({ error: 'specialization comes from Battle.net' }, { status: 409 }),
      ),
    )
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Blacksmithing specialization' }), 'Armorsmith')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    expect(await dialog.findByRole('alert')).toHaveTextContent('specialization comes from Battle.net')
  })

  it('should save the character before its specialization when an officer changes both', async () => {
    signInAs(officer)
    serveRoster([{ ...ragnok, professions: [smithing] }])
    const sent: unknown[] = []
    server.use(
      http.patch('/api/roster/:id', async ({ request, params }) => {
        sent.push({ character: params.id, body: await request.json() })
        return HttpResponse.json(ragnok)
      }),
      http.patch('/api/professions/:id/specialization', async ({ request, params }) => {
        sent.push({ profession: params.id, body: await request.json() })
        return HttpResponse.json({})
      }),
    )
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')
    await user.clear(dialog.getByLabelText('Raid team'))
    await user.type(dialog.getByLabelText('Raid team'), 'Team Beta')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Blacksmithing specialization' }), 'Armorsmith')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(sent).toEqual([
      { character: 'char-1', body: { raidTeam: 'Team Beta' } },
      { profession: 'smith-row', body: { specialization: 'Armorsmith' } },
    ])
  })

  it('should show the saved character in the roster when only its specialization fails to save', async () => {
    signInAs(officer)
    let stored: Character = { ...ragnok, professions: [smithing] }
    server.use(
      http.get('/api/roster', () => HttpResponse.json([stored])),
      http.patch('/api/roster/:id', () => {
        stored = { ...stored, raidTeam: 'Team Beta' }
        return HttpResponse.json(stored)
      }),
      http.patch('/api/professions/:id/specialization', () =>
        HttpResponse.json({ error: 'specialization comes from Battle.net' }, { status: 409 }),
      ),
    )
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')
    await user.clear(dialog.getByLabelText('Raid team'))
    await user.type(dialog.getByLabelText('Raid team'), 'Team Beta')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Blacksmithing specialization' }), 'Armorsmith')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    expect(await dialog.findByRole('alert')).toHaveTextContent('specialization comes from Battle.net')
    expect(await screen.findByText('Team Beta')).toBeInTheDocument()
  })

  it('should disable the specialization picker when the value comes from Battle.net', async () => {
    signInAs(officer)
    serveRoster([
      { ...ragnok, professions: [{ ...smithing, specialization: 'Weaponsmith', specializationSource: 'blizzard' }] },
    ])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)

    const dialog = await openEditDialog(user, 'Ragnok')

    const picker = dialog.getByRole('combobox', { name: 'Blacksmithing specialization (from Battle.net)' })
    expect(picker).toBeDisabled()
    expect(picker).toHaveValue('Weaponsmith')
  })

  it('should keep the specialization picker enabled when the value comes from quests or recipes', async () => {
    signInAs(officer)
    serveRoster([
      { ...ragnok, professions: [{ ...smithing, specialization: 'Weaponsmith', specializationSource: 'quest' }] },
    ])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)

    const dialog = await openEditDialog(user, 'Ragnok')

    const picker = dialog.getByRole('combobox', { name: 'Blacksmithing specialization (from quests and recipes)' })
    expect(picker).toBeEnabled()
    expect(picker).toHaveValue('Weaponsmith')
  })

  it('should show the sub-specialization selected when the character has one', async () => {
    signInAs(officer)
    serveRoster([
      { ...ragnok, professions: [{ ...smithing, specialization: 'Swordsmith', specializationSource: 'quest' }] },
    ])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)

    const dialog = await openEditDialog(user, 'Ragnok')

    const picker = dialog.getByRole('combobox', { name: 'Blacksmithing specialization (from quests and recipes)' })
    expect(picker).toHaveValue('Swordsmith')
  })

  it('should show no specialization picker when the profession is not saved on the character yet', async () => {
    signInAs(officer)
    serveRoster([ragnok])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')

    await user.selectOptions(dialog.getByRole('combobox', { name: 'Primary profession 1' }), 'Blacksmithing')

    expect(dialog.queryByRole('combobox', { name: 'Blacksmithing specialization' })).not.toBeInTheDocument()
  })
})

describe('Roster management optional spec', () => {
  it('should save another field without sending a spec when an officer edits a character that has none', async () => {
    signInAs(officer)
    const calls = serveRoster([{ ...ragnok, spec: null }])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')

    await user.clear(dialog.getByLabelText('Raid team'))
    await user.type(dialog.getByLabelText('Raid team'), 'Team Beta')
    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(calls.updated).toEqual([{ id: 'char-1', body: { raidTeam: 'Team Beta' } }])
  })

  it('should save a crafting specialization when an officer edits a character that has no spec', async () => {
    signInAs(officer)
    const calls = serveRoster([{ ...ragnok, spec: null, professions: [smithing] }])
    const sent: unknown[] = []
    server.use(
      http.patch('/api/professions/:id/specialization', async ({ request, params }) => {
        sent.push({ id: params.id, body: await request.json() })
        return HttpResponse.json({})
      }),
    )
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Blacksmithing specialization' }), 'Armorsmith')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(sent).toEqual([{ id: 'smith-row', body: { specialization: 'Armorsmith' } }])
    expect(calls.updated).toEqual([])
  })

  it('should keep the dialog open without saving when an officer clears the spec of a character that has one', async () => {
    signInAs(officer)
    const calls = serveRoster([ragnok])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openEditDialog(user, 'Ragnok')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Spec' }), 'Select spec')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    expect(screen.getByRole('dialog', { name: 'Edit Ragnok' })).toBeInTheDocument()
    expect(dialog.getByRole('combobox', { name: 'Spec' })).toBeInvalid()
    expect(calls.updated).toEqual([])
  })

  it('should keep the add dialog open without saving when an officer adds a character with no spec', async () => {
    signInAs(officer)
    const calls = serveRoster([ragnok])
    const user = userEvent.setup()
    renderWithProviders(<Roster />)
    const dialog = await openAddDialog(user)
    await user.type(dialog.getByLabelText('Name'), 'Aeliana')
    await user.type(dialog.getByLabelText('Secondary name'), 'Stormwind')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Class' }), 'Priest')
    await user.selectOptions(dialog.getByRole('combobox', { name: 'Role' }), 'healer')

    await user.click(dialog.getByRole('button', { name: 'Save character' }))

    expect(screen.getByRole('dialog', { name: 'Add character' })).toBeInTheDocument()
    expect(dialog.getByRole('combobox', { name: 'Spec' })).toBeInvalid()
    expect(calls.created).toEqual([])
  })
})
