import { screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { describe, expect, it } from 'vitest'
import { server } from '../../mocks/server'
import { renderWithProviders } from '../../testUtils'
import { OfficerStreams } from './OfficerStreams'

function definitions(container: HTMLElement): (string | null)[] {
  return within(container)
    .getAllByRole('definition')
    .map((item) => item.textContent)
}

describe('OfficerStreams', () => {
  it('should list each channel with its name, platform, channel and status when an officer opens the page', async () => {
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const list = await screen.findByRole('list', { name: 'Channels' })
    expect(definitions(within(list).getByRole('listitem', { name: 'Thundermane' }))).toEqual([
      'Thundermane',
      'Twitch',
      'thundermane',
      'approved',
    ])
    expect(definitions(within(list).getByRole('listitem', { name: 'Moonveil' }))).toEqual([
      'Moonveil',
      'YouTube',
      '@moonveil',
      'approved',
    ])
  })

  it('should say there are no channels when the list is empty', async () => {
    server.use(http.get('/api/streams/manage', () => HttpResponse.json([])))

    renderWithProviders(<OfficerStreams />, '/officer/streams')

    expect(await screen.findByText('No channels yet.')).toBeInTheDocument()
  })

  it('should say the channels could not be loaded when the request fails', async () => {
    server.use(http.get('/api/streams/manage', () => new HttpResponse(null, { status: 500 })))

    renderWithProviders(<OfficerStreams />, '/officer/streams')

    // The page retries once before giving up, so this waits past the retry delay.
    expect(await screen.findByText('Channels could not be loaded.', {}, { timeout: 3000 })).toBeInTheDocument()
  })

  it('should tell an anonymous visitor to log in when the server answers 401', async () => {
    server.use(http.get('/api/streams/manage', () => new HttpResponse(null, { status: 401 })))

    renderWithProviders(<OfficerStreams />, '/officer/streams')

    expect(await screen.findByText('Only officers can manage streams.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Log in with Discord' })).toBeInTheDocument()
  })

  it('should not offer a login link when a member who is not an officer opens the page', async () => {
    server.use(http.get('/api/streams/manage', () => new HttpResponse(null, { status: 403 })))

    renderWithProviders(<OfficerStreams />, '/officer/streams')

    expect(await screen.findByText('Only officers can manage streams.')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Log in with Discord' })).not.toBeInTheDocument()
  })

  it('should send the platform, channel and name when the officer adds a Twitch channel', async () => {
    const user = userEvent.setup()
    let postBody: unknown
    server.use(
      http.post('/api/streams', async ({ request }) => {
        postBody = await request.json()
        return HttpResponse.json({ id: 'stream-3' }, { status: 201 })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const form = await screen.findByRole('form', { name: 'Add a channel' })
    await user.type(within(form).getByRole('textbox', { name: /Twitch login/ }), 'emberfist')
    await user.type(within(form).getByRole('textbox', { name: 'Display name' }), 'Emberfist')
    await user.click(within(form).getByRole('button', { name: 'Add channel' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Added Emberfist.')
    expect(postBody).toEqual({ platform: 'twitch', channel: 'emberfist', streamerName: 'Emberfist' })
  })

  it('should ask for a YouTube channel ID when the officer picks YouTube', async () => {
    const user = userEvent.setup()
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const form = await screen.findByRole('form', { name: 'Add a channel' })
    await user.selectOptions(within(form).getByRole('combobox', { name: 'Platform' }), 'youtube')

    expect(within(form).getByRole('textbox', { name: /YouTube @handle or channel ID/ })).toBeInTheDocument()
  })

  it("should show the server's message when adding a channel is rejected", async () => {
    const user = userEvent.setup()
    server.use(
      http.post('/api/streams', () => HttpResponse.json({ error: 'twitch does not know that channel' }, { status: 422 })),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const form = await screen.findByRole('form', { name: 'Add a channel' })
    await user.type(within(form).getByRole('textbox', { name: /Twitch login/ }), 'thundermaen')
    await user.type(within(form).getByRole('textbox', { name: 'Display name' }), 'Thundermane')
    await user.click(within(form).getByRole('button', { name: 'Add channel' }))

    expect(await within(form).findByRole('alert')).toHaveTextContent('twitch does not know that channel')
  })

  it('should send the new name and channel when the officer edits a channel', async () => {
    const user = userEvent.setup()
    let putBody: unknown
    server.use(
      http.put('/api/streams/stream-1', async ({ request }) => {
        putBody = await request.json()
        return HttpResponse.json({ id: 'stream-1' })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const row = await screen.findByRole('listitem', { name: 'Thundermane' })
    await user.click(within(row).getByRole('button', { name: 'Edit' }))
    const name = within(row).getByRole('textbox', { name: 'Display name' })
    await user.clear(name)
    await user.type(name, 'Thundermane the Bold')
    await user.click(within(row).getByRole('button', { name: 'Save' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Saved Thundermane the Bold.')
    expect(putBody).toEqual({ streamerName: 'Thundermane the Bold', channel: 'thundermane' })
  })

  it('should not send a request when the officer cancels an edit', async () => {
    const user = userEvent.setup()
    let saved = false
    server.use(
      http.put('/api/streams/stream-1', () => {
        saved = true
        return HttpResponse.json({ id: 'stream-1' })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const row = await screen.findByRole('listitem', { name: 'Thundermane' })
    await user.click(within(row).getByRole('button', { name: 'Edit' }))
    await user.click(within(row).getByRole('button', { name: 'Cancel edit' }))

    expect(within(row).getByRole('button', { name: 'Edit' })).toBeInTheDocument()
    expect(saved).toBe(false)
  })

  it('should delete the channel only after the officer confirms the removal', async () => {
    const user = userEvent.setup()
    let deleted = false
    server.use(
      http.delete('/api/streams/stream-1', () => {
        deleted = true
        return new HttpResponse(null, { status: 204 })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const row = await screen.findByRole('listitem', { name: 'Thundermane' })
    await user.click(within(row).getByRole('button', { name: 'Remove' }))
    expect(deleted).toBe(false)
    await user.click(within(row).getByRole('button', { name: 'Confirm remove' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Removed Thundermane.')
    expect(deleted).toBe(true)
  })

  it('should keep the channel and send nothing when the officer cancels a removal', async () => {
    const user = userEvent.setup()
    let deleted = false
    server.use(
      http.delete('/api/streams/stream-1', () => {
        deleted = true
        return new HttpResponse(null, { status: 204 })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const row = await screen.findByRole('listitem', { name: 'Thundermane' })
    await user.click(within(row).getByRole('button', { name: 'Remove' }))
    await user.click(within(row).getByRole('button', { name: 'Cancel remove' }))

    expect(within(row).getByRole('button', { name: 'Remove' })).toBeInTheDocument()
    expect(deleted).toBe(false)
  })

  const pendingSubmission = {
    id: 'stream-9',
    streamerName: 'Emberfist',
    platform: 'twitch',
    channel: 'emberfist',
    handle: null,
    channelUrl: 'https://twitch.tv/emberfist',
    status: 'pending',
    ownerName: 'Ember',
    declineReason: '',
  }

  it('should list each pending submission with who submitted it when an officer opens the page', async () => {
    server.use(http.get('/api/streams/manage', () => HttpResponse.json([pendingSubmission])))

    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const list = await screen.findByRole('list', { name: 'Pending submissions' })
    expect(definitions(within(list).getByRole('listitem', { name: 'Submission Emberfist' }))).toEqual([
      'Emberfist',
      'Twitch',
      'emberfist',
      'Ember',
    ])
  })

  it('should say no submissions are waiting when every channel is already reviewed', async () => {
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    expect(await screen.findByText('No submissions are waiting.')).toBeInTheDocument()
  })

  it('should send an approval when the officer approves a submission', async () => {
    const user = userEvent.setup()
    let patchBody: unknown
    server.use(
      http.get('/api/streams/manage', () => HttpResponse.json([pendingSubmission])),
      http.patch('/api/streams/stream-9', async ({ request }) => {
        patchBody = await request.json()
        return HttpResponse.json({ ...pendingSubmission, status: 'approved' })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const item = await screen.findByRole('listitem', { name: 'Submission Emberfist' })
    await user.click(within(item).getByRole('button', { name: 'Approve' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Approved Emberfist.')
    expect(patchBody).toEqual({ status: 'approved', reason: '' })
  })

  it('should send the reason when the officer declines a submission', async () => {
    const user = userEvent.setup()
    let patchBody: unknown
    server.use(
      http.get('/api/streams/manage', () => HttpResponse.json([pendingSubmission])),
      http.patch('/api/streams/stream-9', async ({ request }) => {
        patchBody = await request.json()
        return HttpResponse.json({ ...pendingSubmission, status: 'declined' })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const item = await screen.findByRole('listitem', { name: 'Submission Emberfist' })
    await user.type(within(item).getByRole('textbox', { name: 'Reason (optional)' }), ' Use your main ')
    await user.click(within(item).getByRole('button', { name: 'Decline' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Declined Emberfist.')
    expect(patchBody).toEqual({ status: 'declined', reason: 'Use your main' })
  })

  it("should show the server's message when resolving a submission fails", async () => {
    const user = userEvent.setup()
    server.use(
      http.get('/api/streams/manage', () => HttpResponse.json([pendingSubmission])),
      http.patch('/api/streams/stream-9', () =>
        HttpResponse.json({ error: 'that submission is no longer pending' }, { status: 409 }),
      ),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const item = await screen.findByRole('listitem', { name: 'Submission Emberfist' })
    await user.click(within(item).getByRole('button', { name: 'Approve' }))

    expect(await within(item).findByRole('alert')).toHaveTextContent('that submission is no longer pending')
  })

  it('should show a declined channel with its submitter and reason under Channels', async () => {
    server.use(
      http.get('/api/streams/manage', () =>
        HttpResponse.json([{ ...pendingSubmission, status: 'declined', declineReason: 'Use your main' }]),
      ),
    )

    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const list = await screen.findByRole('list', { name: 'Channels' })
    expect(definitions(within(list).getByRole('listitem', { name: 'Emberfist' }))).toEqual([
      'Emberfist',
      'Twitch',
      'emberfist',
      'declined',
      'Ember',
      'Use your main',
    ])
  })

  const userBlock = {
    id: 'block-1',
    kind: 'user',
    userName: 'Ember',
    platform: null,
    channel: null,
    reason: 'Spam',
    createdAt: '2026-12-05T12:00:00Z',
  }
  const channelBlock = {
    id: 'block-2',
    kind: 'channel',
    userName: null,
    platform: 'twitch',
    channel: 'emberfist',
    reason: '',
    createdAt: '2026-12-05T13:00:00Z',
  }

  it('should list each block with what it blocks and why when an officer opens the page', async () => {
    server.use(http.get('/api/streams/blocks', () => HttpResponse.json([channelBlock, userBlock])))

    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const list = await screen.findByRole('list', { name: 'Blocks' })
    expect(definitions(within(list).getByRole('listitem', { name: 'Twitch channel emberfist' }))).toEqual([
      'Twitch channel emberfist',
      'None',
    ])
    expect(definitions(within(list).getByRole('listitem', { name: 'Member Ember' }))).toEqual(['Member Ember', 'Spam'])
  })

  it('should say nothing is blocked when there are no blocks', async () => {
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    expect(await screen.findByText('Nothing is blocked.')).toBeInTheDocument()
  })

  it('should send the channel and reason when the officer blocks a channel by name', async () => {
    const user = userEvent.setup()
    let postBody: unknown
    server.use(
      http.post('/api/streams/blocks', async ({ request }) => {
        postBody = await request.json()
        return HttpResponse.json(channelBlock, { status: 201 })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const form = await screen.findByRole('form', { name: 'Block a channel' })
    await user.type(within(form).getByRole('textbox', { name: /Twitch login/ }), 'emberfist')
    await user.type(within(form).getByRole('textbox', { name: 'Reason (optional)' }), ' Impersonator ')
    await user.click(within(form).getByRole('button', { name: 'Block channel' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Blocked emberfist.')
    expect(postBody).toEqual({ platform: 'twitch', channel: 'emberfist', reason: 'Impersonator' })
  })

  it("should show the server's message when blocking a channel fails", async () => {
    const user = userEvent.setup()
    server.use(
      http.post('/api/streams/blocks', () => HttpResponse.json({ error: 'that is already blocked' }, { status: 409 })),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const form = await screen.findByRole('form', { name: 'Block a channel' })
    await user.type(within(form).getByRole('textbox', { name: /Twitch login/ }), 'emberfist')
    await user.click(within(form).getByRole('button', { name: 'Block channel' }))

    expect(await within(form).findByRole('alert')).toHaveTextContent('that is already blocked')
  })

  it('should block the submitter with the reason when the officer blocks from a submission', async () => {
    const user = userEvent.setup()
    let postBody: unknown
    server.use(
      http.get('/api/streams/manage', () => HttpResponse.json([pendingSubmission])),
      http.post('/api/streams/stream-9/block', async ({ request }) => {
        postBody = await request.json()
        return HttpResponse.json(userBlock, { status: 201 })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const item = await screen.findByRole('listitem', { name: 'Submission Emberfist' })
    await user.type(within(item).getByRole('textbox', { name: 'Reason (optional)' }), 'Spam')
    await user.click(within(item).getByRole('button', { name: 'Block submitter' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Blocked Ember.')
    expect(postBody).toEqual({ scope: 'user', reason: 'Spam' })
  })

  it('should block the channel when the officer blocks the channel of a submission', async () => {
    const user = userEvent.setup()
    let postBody: unknown
    server.use(
      http.get('/api/streams/manage', () => HttpResponse.json([pendingSubmission])),
      http.post('/api/streams/stream-9/block', async ({ request }) => {
        postBody = await request.json()
        return HttpResponse.json(channelBlock, { status: 201 })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const item = await screen.findByRole('listitem', { name: 'Submission Emberfist' })
    await user.click(within(item).getByRole('button', { name: 'Block channel' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Blocked emberfist.')
    expect(postBody).toEqual({ scope: 'channel', reason: '' })
  })

  it('should lift the block when the officer unblocks', async () => {
    const user = userEvent.setup()
    let unblocked = false
    server.use(
      http.get('/api/streams/blocks', () => HttpResponse.json(unblocked ? [] : [userBlock])),
      http.delete('/api/streams/blocks/block-1', () => {
        unblocked = true
        return new HttpResponse(null, { status: 204 })
      }),
    )
    renderWithProviders(<OfficerStreams />, '/officer/streams')

    const row = await screen.findByRole('listitem', { name: 'Member Ember' })
    await user.click(within(row).getByRole('button', { name: 'Unblock' }))

    expect(await screen.findByRole('status')).toHaveTextContent('Unblocked Member Ember.')
    expect(await screen.findByText('Nothing is blocked.')).toBeInTheDocument()
  })
})
