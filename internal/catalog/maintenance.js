(() => {
  const el = document.currentScript
  const page = el.hasAttribute("data-maintenance")
  if (page && el.dataset.maintenance !== "GET") return
  if (page) {
    const retry = document.querySelector("a")
    retry.href = location.href
    retry.onclick = event => {
      event.preventDefault()
      location.reload()
    }
    document.querySelector("p").textContent = "Stiamo lavorando al servizio. La pagina si aggiornerà automaticamente."
  }
  let source, banner, timer, reconnect
  function reset() {
    clearInterval(timer)
    banner?.remove()
    banner = null
  }
  function refresh() {
    source.close()
    reset()
    location.reload()
  }
  function listen() {
    clearTimeout(reconnect)
    source?.close()
    source = new EventSource("/.pilot/maintenance-events")
    source.onmessage = ({ data }) => {
      if (data === "off") return page ? refresh() : reset()
      if (page || banner || !data.startsWith("on:")) return
      const secs = Number(data.slice(3))
      if (!secs) return refresh()
      const end = Date.now() + secs * 1000
      banner = document.createElement("aside")
      const root = banner.attachShadow({mode:"open"})
      root.innerHTML = `<link rel="stylesheet" href="/.pilot/maintenance.css"><div hidden><section role="alert"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1018 226" fill="none" aria-hidden="true" focusable="false" class="avel-brand-asset avel-brand-asset--md avel-brand-asset--original"><g fill="currentColor"><path d="M0 225 128 13Q135 0 151 0H201Q215 0 223 14L351 215 109 212 138 164Q144 153 157 153H230L175 67 78 225Z"></path><path d="M282 27H351L435 166 520 27H588L474 216H396Z"></path><path d="M614 27H793V71H664V100H782V142H664V171H798V216H601V40Q601 27 614 27Z"></path><path d="M831 27H891V167H1018V216H831Z"></path></g></svg><strong>Manutenzione in corso</strong><span>Aggiornamento automatico</span></section><b role="timer" aria-label="Tempo rimanente"><svg viewBox="0 0 68 68"><circle cx="34" cy="34" r="32" fill="none" stroke="#79dbff" stroke-width="4" pathLength="100" stroke-dasharray="100"/></svg><time></time></b></div>`
      const time = root.querySelector("time")
      root.querySelector("link").onload = () => { root.querySelector("div").hidden = false }
      document.body.append(banner)
      root.querySelector("circle").animate({strokeDashoffset:["0px","100px"]}, {duration:secs*1000,fill:"forwards"})
      function tick() {
        const left = Math.ceil((end - Date.now()) / 1000)
        if (left <= 0) return refresh()
        time.textContent = left + " s"
      }
      timer = setInterval(tick,1000)
      tick()
    }
    source.onerror = () => {
      if (source.readyState === EventSource.CLOSED) reconnect = setTimeout(listen, 5000)
    }
  }
  addEventListener("pagehide", () => { source.close(); clearTimeout(reconnect); reset() })
  addEventListener("pageshow", e => { if (e.persisted) listen() })
  addEventListener("online", listen)
  listen()
})()
