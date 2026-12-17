import { decode } from './audio.js'

const player = document.querySelector('.player')
const play = player.querySelector('button')
const seek = player.querySelector('input')
const time = player.querySelector('time')
let context,
  track,
  source,
  startedAt,
  position = 0

async function load() {
  const [module, packet] = await Promise.all(
    ['paku.wasm', 'theme.paku'].map(async (path) => {
      const response = await fetch(new URL(path, import.meta.url))
      if (!response.ok) throw new Error(response.statusText)
      return response.arrayBuffer()
    }),
  )
  const { samples, rate } = await decode(module, new Uint8Array(packet))
  track = context.createBuffer(1, samples.length, rate)
  const output = track.getChannelData(0)
  for (let i = 0; i < samples.length; i++) output[i] = samples[i] / 32768
}

function display(seconds) {
  position = seconds
  seek.value = seconds
  time.textContent = '0:' + String(Math.floor(seconds)).padStart(2, '0')
  player.style.setProperty('--progress', (100 * seconds) / seek.max + '%')
}

function stop() {
  if (!source) return
  source.onended = null
  source.stop()
  source = null
  play.setAttribute('aria-label', 'Play Paku theme')
  player.classList.remove('playing')
}

function start() {
  if (position >= track.duration) display(0)
  const node = context.createBufferSource()
  node.buffer = track
  node.connect(context.destination)
  node.onended = () => {
    stop()
    display(0)
  }
  startedAt = context.currentTime - position
  source = node
  node.start(0, position)
  play.setAttribute('aria-label', 'Pause Paku theme')
  player.classList.add('playing')
  requestAnimationFrame(function tick() {
    if (source !== node) return
    display(Math.min(track.duration, context.currentTime - startedAt))
    requestAnimationFrame(tick)
  })
}

play.addEventListener('click', async () => {
  if (source) return stop()
  player.querySelector('[role=status]').textContent = 'Paku theme'
  play.disabled = true
  try {
    context ??= new AudioContext()
    await context.resume()
    if (!track) await load()
    start()
  } catch (error) {
    console.error(error)
    player.querySelector('[role=status]').textContent = 'Playback failed. Try again.'
  } finally {
    play.disabled = false
  }
})

seek.addEventListener('input', () => {
  display(seek.valueAsNumber)
  if (source) {
    stop()
    start()
  }
})
