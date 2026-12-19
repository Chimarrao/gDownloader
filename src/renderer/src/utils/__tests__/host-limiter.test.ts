import { describe, expect, it } from 'vitest'
import { createHostLimiter } from '../host-limiter'

describe('createHostLimiter', () => {
  it('respeita o teto por chave e libera em ordem', async () => {
    const limiter = createHostLimiter(() => 2)
    const a = await limiter.acquire('site')
    const b = await limiter.acquire('site')
    let third = false
    const pending = limiter.acquire('site').then((release) => {
      third = true
      return release
    })
    await Promise.resolve()
    expect(third).toBe(false)
    a()
    const release = await pending
    expect(third).toBe(true)
    b()
    release()
  })

  it('chaves diferentes não se bloqueiam', async () => {
    const limiter = createHostLimiter(() => 1)
    await limiter.acquire('a')
    await expect(limiter.acquire('b')).resolves.toBeTypeOf('function')
  })

  it('liberar duas vezes não abre vaga extra', async () => {
    const limiter = createHostLimiter(() => 1)
    const first = await limiter.acquire('x')
    first()
    first()
    await limiter.acquire('x')
    let second = false
    void limiter.acquire('x').then(() => { second = true })
    await Promise.resolve()
    expect(second).toBe(false)
  })
})
