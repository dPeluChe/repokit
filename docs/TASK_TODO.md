# repokit: Task TODO

> Lo terminado se archiva en `docs/TASK_COMPLETED/YYMM.md`.

## Salida de flowkit

- [ ] **Migrar los repos**: uno propio, uno de equipo y después el resto, con `repokit clean`. `added: 2026-12-22`
- [ ] **Quitar los hooks globales de flowkit** (`repokit clean --machine`) cuando no quede ningún repo que los necesite. `added: 2026-12-22`
- [ ] **Skills**: que `preship` y `coding-standards` lean `.repokit.yml`; hasta entonces se queda el bloque `preship config`. `added: 2026-12-22`
- [ ] **Lo que sigue en flowkit** (docs-health, changelog, janitor, workspace-health y los escáneres): cada pieza pasa a su skill o se retira. `added: 2026-12-22`

## Ideas

- [ ] **Windows**: solo no compila `internal/update` (`Setsid`), pero también falta encontrar el `sh` de Git, instalador, reemplazar el `.exe` en uso, que el guard lea PowerShell y CI. Cuando alguien del equipo lo necesite. `added: 2026-12-22`
- [ ] **Aviso de changelog**: nota cuando un cambio para usuarios no trae su línea, solo en repos que lo usen. `added: 2026-12-22`
- [ ] **Paquete en npm**, como trs, si el instalador con curl no basta para el equipo. `added: 2026-12-22`

- [ ] **`doctor --lint` para Swift, Go y shell**: hoy cubre JavaScript, TypeScript, Astro, Vue, Svelte y Python. `added: 2026-12-22`
