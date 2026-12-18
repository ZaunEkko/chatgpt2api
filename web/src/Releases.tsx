export default function Releases({ text, current }: { text: string; current: string }) {
  return (
    <div className="releases">
      {text
        .split(/^## /m)
        .slice(1)
        .map((block) => {
          const [title, ...rows] = block.trim().split(/\r?\n/)
          const [version, date] = title.split(' - ')
          return (
            <section className="release" key={version}>
              <header>
                <div className="row">
                  <h3>v{version}</h3>
                  {current === version && <span className="tag">当前</span>}
                </div>
                <time>{date}</time>
              </header>
              {rows.map((line, i) => {
                const match = /^\+\s+\[([^\]]+)\]\s*(.+)/.exec(line)
                return match ? (
                  <div className="change" key={i}>
                    <span className="tag" data-kind={match[1]}>
                      {match[1]}
                    </span>
                    <span>{match[2]}</span>
                  </div>
                ) : null
              })}
            </section>
          )
        })}
    </div>
  )
}
