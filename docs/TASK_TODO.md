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

- [ ] **Rodeos con `gh`**: borrar una rama remota con `gh api`, `gh repo delete` y `gh pr merge --admin`. Los tres ya se usaron de verdad. `added: 2026-12-22`
- [ ] **`REPOKIT_GUARD=off` lo confirma la persona**: hoy lo puede escribir el agente. En Claude Code el guard puede contestar "ask" y la pregunta le llega a la persona; Codex todavía no lo soporta, ahí se queda como está. Probarlo también en modo automático. Sin abusos medidos: va después de los rodeos. `added: 2026-12-22`
- [ ] **`rm -rf` fuera de lugar pide autorización**: decidido por el dueño el 22 dic 2026. Con "ask" en Claude Code; en Codex se bloquea y el agente se lo pide a la persona. `added: 2026-12-22`
  - **Pide permiso:** el repo completo o su `.git` (también `./*` desde su raíz), el workspace que contiene varios repos, la carpeta personal o algo más arriba, y cualquier carpeta fuera del repo o workspace donde trabaja.
  - **Pasa:** lo que está dentro del repo o workspace, las carpetas temporales y las cachés.
  - **Medido:** 90% de 8,828 rutas borradas pasaría sin aviso. Pedirían permiso 30 (repo completo o carpeta personal) y 514 fuera del repo, unas 9 al día; antes de activarlo, revisar esas 514 y quitar las que corren en otra máquina por SSH.
  - Una ruta con una variable que el comando no define (3%) no se puede juzgar: pasa, y se documenta como límite.

### 3. Que el gate diga más

- [ ] **Errores tragados**: nota cuando la rama agrega un `catch` vacío o un `except: pass`. Medido: 349 en 90 días, en 20 repos. `added: 2026-12-22`
- [ ] **Menos pruebas que antes**: una línea con cuántas pruebas quedaron de menos en la rama. Hoy solo ve el archivo borrado completo o tres aserciones menos en un archivo. Es nota: los casos medidos eran refactors. `added: 2026-12-22`
- [ ] **Proyectos con lint en rojo**: guardar los errores que ya existen y fallar solo por los nuevos, como hk. Antes, confirmar en un repo con deuda que su linter no lo trae ya. `added: 2026-12-22`

### 4. Con los skills

Los cambios van en `dPeluChe/skills`, por PR y con sus evals. Un skill usa repokit si está y funciona sin él.

| Skill | Qué usaría |
|---|---|
| `preship` | Los checks de `.repokit.yml` y `repokit gate` como evidencia |
| `kickoff` | `repokit setup`, `docs` y `orphans` al revisar un proyecto |
| `coding-standards` | `repokit doctor --lint`; una regla que falla dos veces se vuelve un check de `.repokit.yml` |
| `doctos` | `repokit docs` y `orphans`; avisar si `CLAUDE.md` o `AGENTS.md` pasa de 200 líneas |

## Salida de flowkit

- [ ] **Migrar los repos**: uno propio, uno de equipo y después el resto, con `repokit clean`. `added: 2026-12-22`
- [ ] **Quitar los hooks globales de flowkit** (`repokit clean --machine`) cuando no quede ningún repo que los necesite. `added: 2026-12-22`
- [ ] **Skills**: que `preship` y `coding-standards` lean `.repokit.yml`; hasta entonces se queda el bloque `preship config`. `added: 2026-12-22`
- [ ] **Lo que sigue en flowkit** (docs-health, changelog, janitor, workspace-health y los escáneres): cada pieza pasa a su skill o se retira. `added: 2026-12-22`

## Ideas

- [ ] **Windows**: solo no compila `internal/update` (`Setsid`), pero también falta encontrar el `sh` de Git, instalador, reemplazar el `.exe` en uso, que el guard lea PowerShell y CI. Cuando alguien del equipo lo necesite. `added: 2026-12-22`
- [ ] **Aviso de changelog**: nota cuando un cambio para usuarios no trae su línea, solo en repos que lo usen. `added: 2026-12-22`
- [ ] **Paquete en npm**, como trs, si el instalador con curl no basta para el equipo. `added: 2026-12-22`
