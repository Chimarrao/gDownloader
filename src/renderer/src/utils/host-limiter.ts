// Limita quantas tarefas rodam ao mesmo tempo por "chave" (por exemplo, um site).
//
// O Capturador consulta nome e tamanho de cada link. Com milhares de links do mesmo site, disparar
// todas as consultas juntas faz o site bloquear e a tela travar. Este limitador deixa só `cap`
// consultas por chave em andamento; as demais esperam a sua vez, em ordem.

export interface HostLimiter {
  /** Espera uma vaga para `key` e devolve a função que libera a vaga (chame sempre, até em erro). */
  acquire(key: string): Promise<() => void>
}

/** Cria um limitador. `capFor(key)` diz o teto de tarefas simultâneas daquela chave (mínimo 1). */
export function createHostLimiter(capFor: (key: string) => number): HostLimiter {
  const running = new Map<string, number>()
  const waiting = new Map<string, Array<() => void>>()

  const release = (key: string): void => {
    const next = waiting.get(key)?.shift()
    if (next) {
      // a vaga passa direto para o próximo da fila, sem baixar o contador
      next()
      return
    }
    const left = (running.get(key) ?? 1) - 1
    if (left <= 0) running.delete(key)
    else running.set(key, left)
  }

  return {
    acquire(key) {
      const cap = Math.max(1, capFor(key))
      const make = (): (() => void) => {
        let done = false
        return () => {
          if (done) return
          done = true
          release(key)
        }
      }
      if ((running.get(key) ?? 0) < cap) {
        running.set(key, (running.get(key) ?? 0) + 1)
        return Promise.resolve(make())
      }
      return new Promise((resolve) => {
        const queue = waiting.get(key) ?? []
        queue.push(() => resolve(make()))
        waiting.set(key, queue)
      })
    },
  }
}
