const toggle = document.querySelector('.toggle')
function setOpen(open) {
  toggle.setAttribute('aria-expanded', String(open))
  document.querySelector('#menu').classList.toggle('open', open)
}
toggle.addEventListener('click', () => setOpen(toggle.getAttribute('aria-expanded') !== 'true'))
document.addEventListener('keydown', (event) => {
  if (event.key === 'Escape' && toggle.getAttribute('aria-expanded') === 'true') {
    setOpen(false)
    toggle.focus()
  }
})
document.addEventListener('click', (event) => {
  if (!toggle.contains(event.target)) setOpen(false)
})

for (const block of document.querySelectorAll('pre')) {
  if (!navigator.clipboard) break
  const code = block.querySelector('code')
  const button = document.createElement('button')
  button.textContent = 'Copy'
  button.addEventListener('click', async () => {
    try {
      await navigator.clipboard.writeText(code.textContent.trimEnd())
      button.textContent = 'Copied'
    } catch {
      button.textContent = 'Select text'
      window.getSelection().selectAllChildren(code)
    }
    setTimeout(() => (button.textContent = 'Copy'), 1800)
  })
  block.append(button)
}
