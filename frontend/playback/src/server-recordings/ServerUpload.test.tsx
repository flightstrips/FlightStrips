import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { RecordingAuth } from './auth'
import { makeSession } from '@/test/fixtures'
import { webcrypto } from 'node:crypto'

const auth = vi.hoisted(() => ({value: {} as RecordingAuth}))
const importer = vi.hoisted(() => vi.fn())
vi.mock('./auth', () => ({useRecordingAuth: () => auth.value}))
vi.mock('@/core/importer', () => ({importRecording: importer}))
import { ServerUpload } from './ServerUpload'

beforeEach(() => {
  vi.stubGlobal('crypto', webcrypto)
  auth.value = {configured: true, loading: false, accountKey: 'owner', name: 'Controller', error: null, apiUrl: 'https://api.example', getToken: vi.fn(async () => 'verified-token'), login: vi.fn(), logout: vi.fn()}
  importer.mockReset().mockResolvedValue(makeSession())
})
afterEach(() => vi.unstubAllGlobals())
const read = (blob: Blob) => new Promise<string>((resolve) => {const reader = new FileReader(); reader.onload = () => resolve(String(reader.result)); reader.readAsText(blob)})
async function choose() {
  await userEvent.upload(screen.getByLabelText('EuroScope recording (.txt)'), new File(['raw recording remains local'], 'my-session.txt', {type: 'text/plain'}))
  fireEvent.change(screen.getByLabelText("Recording's first UTC date"), {target: {value: '2018-07-05'}})
}

describe('private external session uploads', () => {
  it('retries the same normalized resource id after failure and refreshes the account library only on success', async () => {
    const fetch = vi.fn().mockResolvedValueOnce(new Response('', {status: 503})).mockResolvedValueOnce(new Response(null, {status: 204}))
    vi.stubGlobal('fetch', fetch)
    const uploaded = vi.fn()
    render(<ServerUpload onUploaded={uploaded}/>)
    expect(screen.getByRole('button', {name: 'Upload to my account'})).toBeDisabled()
    await choose()
    await userEvent.click(screen.getByRole('button', {name: 'Upload to my account'}))
    expect(await screen.findByRole('alert')).toHaveTextContent('The FlightStrips server is unavailable. Try again later.')
    expect(uploaded).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', {name: 'Upload to my account'}))
    await waitFor(() => expect(uploaded).toHaveBeenCalledOnce())
    expect(fetch.mock.calls[0][0]).toBe(fetch.mock.calls[1][0])
    expect(fetch.mock.calls[0][0]).toMatch(/^https:\/\/api.example\/api\/recordings\/imports\/[\da-f-]+$/)
    const options = fetch.mock.calls[0][1]
    expect(options).toMatchObject({method: 'POST', credentials: 'omit', redirect: 'error', cache: 'no-store', headers: {Authorization: 'Bearer verified-token', 'Content-Type': 'application/json'}})
    const body = JSON.parse(await read(options.body))
    expect(body.startedAt).toBe(Date.UTC(2018, 6, 5) + 1000_000)
    expect(body.events[0]).toMatchObject({type: 'position', callsign: 'SAS123'})
    expect(JSON.stringify(body)).not.toContain('raw recording remains local')
    expect(body).not.toHaveProperty('ownerCid')
  })

  it.each([
    [400, 'invalid recording: invalid event 3', 'The server refused this recording: invalid recording: invalid event 3.'],
    [413, 'recording too large: maximum 1000 uploaded recordings per account', 'reached its limit of uploaded recordings'],
    [413, 'request body too large', "exceeds the server's upload limit"],
    [409, 'recording conflict', 'This recording conflicts with one already stored for your account. Reload the library and try again.'],
    [404, 'not found', "Your account couldn't store this recording. Sign in again and retry."],
    [503, 'recording unavailable', 'The FlightStrips server is unavailable. Try again later.'],
    [502, '', 'The FlightStrips server is unavailable. Try again later.'],
    [429, '', 'The server could not save this recording. Try again.'],
  ])('explains a %i response from the server', async (status, body, message) => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(body, {status})))
    const uploaded = vi.fn()
    render(<ServerUpload onUploaded={uploaded}/>)
    await choose()
    await userEvent.click(screen.getByRole('button', {name: 'Upload to my account'}))
    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    expect(uploaded).not.toHaveBeenCalled()
  })

  it.each([
    ['an expired sign-in', () => vi.fn().mockResolvedValue(new Response('', {status: 401})), 'Your sign-in has expired. Sign in again to continue.', true],
    ['an unreachable server', () => vi.fn().mockRejectedValue(new TypeError('Failed to fetch')), "Couldn't reach the FlightStrips server. Check your connection and try again.", false],
    ['an account the server did not accept', () => vi.fn().mockResolvedValue(new Response('not found', {status: 404})), "Your account couldn't store this recording. Sign in again and retry.", true],
    ['an unavailable server', () => vi.fn().mockResolvedValue(new Response('', {status: 503})), 'The FlightStrips server is unavailable. Try again later.', false],
  ])('explains %s in plain words', async (_, fetch, message, signIn) => {
    vi.stubGlobal('fetch', fetch())
    render(<ServerUpload onUploaded={vi.fn()}/>)
    await choose()
    await userEvent.click(screen.getByRole('button', {name: 'Upload to my account'}))
    expect(await screen.findByRole('alert')).toHaveTextContent(message)
    const again = screen.queryByRole('button', {name: 'Sign in again'})
    expect(!!again).toBe(signIn)
    if (again) {
      await userEvent.click(again)
      expect(auth.value.login).toHaveBeenCalledOnce()
    }
  })

  it('offers sign-in when the token cannot be renewed', async () => {
    const {SignInExpiredError} = await import('./errors')
    auth.value = {...auth.value, getToken: vi.fn(async () => { throw new SignInExpiredError() })}
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    render(<ServerUpload onUploaded={vi.fn()}/>)
    await choose()
    await userEvent.click(screen.getByRole('button', {name: 'Upload to my account'}))
    expect(await screen.findByRole('alert')).toHaveTextContent('Sign in again to continue')
    expect(screen.getByRole('button', {name: 'Sign in again'})).toBeInTheDocument()
    expect(fetch).not.toHaveBeenCalled()
  })

  it('aborts parsing on account changes and cannot upload a previous account\'s pending file', async () => {
    let resolve!: (session: ReturnType<typeof makeSession>) => void
    importer.mockReturnValue(new Promise((done) => {resolve = done}))
    const fetch = vi.fn()
    vi.stubGlobal('fetch', fetch)
    const uploaded = vi.fn()
    const {rerender} = render(<ServerUpload onUploaded={uploaded}/>)
    await choose()
    await userEvent.click(screen.getByRole('button', {name: 'Upload to my account'}))
    auth.value = {...auth.value, accountKey: null}
    rerender(<ServerUpload onUploaded={uploaded}/>)
    expect(importer.mock.calls[0][2].aborted).toBe(true)
    await act(async () => resolve(makeSession()))
    expect(fetch).not.toHaveBeenCalled()
    expect(uploaded).not.toHaveBeenCalled()
    expect(screen.queryByRole('button', {name: 'Upload to my account'})).toBeNull()
  })
})
