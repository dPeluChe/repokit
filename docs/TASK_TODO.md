# repokit: Task TODO

> Lo terminado se archiva en `docs/TASK_COMPLETED/YYMM.md`.

## Plan de mejoras

Sale de estudiar otras herramientas y de medir 60 días de sesiones: [AGENT_TOOLS](RESEARCH/AGENT_TOOLS.md).
Van en este orden, un PR por punto.

### 1. Que el agente no lo olvide

- [x] **Al abrir sesión** (`SessionStart`, Claude Code y Codex): dos o tres líneas con los checks del repo y "corre `repokit gate` antes del PR". También después de compactar, que es cuando el agente pierde las reglas. Sin `.repokit.yml`, una línea que apunte a `repokit setup`; fuera de un repo, nada. `added: 2026-12-22` `completed: 2026-12-22`
- [x] **Recordar lo que ya pasó**: `repokit run` guarda la huella del código que pasó cada check, para que el aviso de fin de turno no pida lo que ya corrió. El push no se salta nada por eso: se probó y se quitó, porque hay cambios que la huella no ve (permisos, fin de línea, filtros, submódulos). `added: 2026-12-22` `completed: 2026-12-22`
- [x] **Al terminar el turno** (`Stop`): si cambió código y sus checks no han pasado, o si debilitó una prueba, se lo dice una vez y el agente sigue. No corre el lint, no insiste con lo mismo (`stop_hook_active`) y solo habla en repos con `.repokit.yml`. Medido: 10% de los turnos que editan código terminan sin ningún check. `added: 2026-12-22` `completed: 2026-12-22`

### 2. Lo que el guard no ve

- [x] **Rodeos con `gh`**: borrar una rama remota o un repo con `gh api`, `gh repo delete` y `gh pr merge --admin`. `added: 2026-12-22` `completed: 2026-12-22`
- [x] **`REPOKIT_GUARD=off` lo confirma la persona** en Claude Code, con la regla que se salta. En Codex se queda como estaba. `added: 2026-12-22` `completed: 2026-12-22`
- [x] **`rm -rf` fuera de lugar pide autorización**: decidido por el dueño el 22 dic 2026. Repo completo o su `.git`, carpeta con repos, carpeta de trabajo completa, carpeta personal y lo que está fuera del repo o workspace. Medido con la regla ya hecha sobre 60 días: unas 120 preguntas, 2 al día. `added: 2026-12-22` `completed: 2026-12-22`

### 3. Que el gate diga más

- [x] **Errores tragados**: nota `swallowed-errors` cuando la rama agrega un `catch` vacío o un `except: pass`. Un comentario adentro basta. Medido sobre 2,963 cambios de 90 días: 77 avisos al principio, la mitad limpieza normal; sin almacenamiento del navegador ni limpieza queda en 1 de cada 100 cambios. `added: 2026-12-22` `completed: 2026-12-22`
- [x] **Menos pruebas que antes**: nota con cuántas quedaron de menos en la rama y en qué archivos. Medido: 19 de 2,963 cambios. `added: 2026-12-22` `completed: 2026-12-22`
- [x] **Proyectos con lint en rojo**: no se construye. ESLint (desde 9.24; 43 de 45 instalaciones locales) y golangci-lint ya fallan solo por errores nuevos. `repokit setup` y CONFIG.md dicen cómo. `added: 2026-12-22` `completed: 2026-12-22`

### 4. Con los skills

Los cambios van en `dPeluChe/skills`, por PR y con sus evals. Un skill usa repokit si está y funciona sin él.

| Skill | Qué usaría |
|---|---|
| `preship` | Los checks de `.repokit.yml` y `repokit gate` como evidencia |
| `kickoff` | `repokit prompt`, `docs` y `orphans` al revisar un proyecto |
| `coding-standards` | `repokit doctor --lint`; una regla que falla dos veces se vuelve un check de `.repokit.yml` |
| `doctos` | `repokit docs` y `orphans`; avisar si `CLAUDE.md` o `AGENTS.md` pasa de 200 líneas |

## Salida de flowkit

- [ ] **Migrar los repos**: uno propio, uno de equipo y después el resto, con `repokit clean`. `added: 2026-12-22`
- [ ] **Quitar los hooks globales de flowkit** (`repokit clean --machine`) cuando no quede ningún repo que los necesite. `added: 2026-12-22`
- [x] **Skills**: `preship` y `coding-standards` leen `.repokit.yml`; el bloque `preship config` queda para los repos sin él. `added: 2026-12-22`
- [ ] **Lo que sigue en flowkit** (workspace-health y los escáneres; `janitor`, `docs` y el check de changelog ya tienen reemplazo): cada pieza pasa a su skill o se retira. `added: 2026-12-22`

## Ideas

- [ ] **`janitor` en muchos repos a la vez**: medido el 23 dic, 2,412 ramas locales en 246 repos. `added: 2026-12-23`
- [ ] **Windows**: solo no compila `internal/update` (`Setsid`), pero también falta encontrar el `sh` de Git, instalador, reemplazar el `.exe` en uso, que el guard lea PowerShell y CI. Cuando alguien del equipo lo necesite. `added: 2026-12-22`
- [ ] **Aviso de changelog**: nota cuando un cambio para usuarios no trae su línea, solo en repos que lo usen. `added: 2026-12-22`
- [ ] **Paquete en npm**, como trs, si el instalador con curl no basta para el equipo. `added: 2026-12-22`
