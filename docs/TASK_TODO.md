# repokit: Task TODO

> Lo terminado se archiva en `docs/TASK_COMPLETED/YYMM.md`.

## Salida de flowkit

- [ ] **Migrar los repos**: uno propio, uno de equipo y después el resto, con `repokit clean`. `added: 2026-12-22`
- [ ] **Quitar los hooks globales de flowkit** (`repokit clean --machine`) cuando no quede ningún repo que los necesite. `added: 2026-12-22`
- [ ] **Lo que sigue en flowkit** (workspace-health y los escáneres; `janitor`, `docs` y el check de changelog ya tienen reemplazo): cada pieza pasa a su skill o se retira. `added: 2026-12-22`

## Ideas

- [ ] **`lowered-bar` no ve una regla de ESLint que entra ya apagada** (`"no-unused-vars": "off"` agregada sobre un preset): solo compara un nivel que baja en el mismo hunk. Lo mostró la revisión del skill `preship`, que mientras lo pide a mano. Antes de bloquear, medir cuántas de esas líneas en repos reales son un ajuste legítimo del preset. `added: 2026-12-29`
- [ ] **Prioridad baja para los checks pesados**: el turno de `heavy` ya evita que coincidan; falta medir si `taskpolicy -c utility` alarga un build que corre solo. Mientras, un proyecto puede ponerlo en su `run`, o con `repokit turn -- taskpolicy -c utility <comando>`. `added: 2026-12-29`
- [ ] **`janitor`, carpetas temporales de otros agentes**: solo conoce las de Claude Code, y la única prueba de dueño es un checkout dentro. Falta ver dónde las dejan Codex y los demás, y si la sesión sigue viva (hoy: cuatro días sin escribir). `added: 2027-01-01`
- [ ] **`janitor`, imágenes de Docker de un repo**: dos scripts de proyecto borran las que llevan su etiqueta; `janitor` no mira imágenes ni caché. `added: 2027-01-01`
- [ ] **Windows**: solo no compila `internal/update` (`Setsid`), pero también falta encontrar el `sh` de Git, instalador, reemplazar el `.exe` en uso, que el guard lea PowerShell y CI. Cuando alguien del equipo lo necesite. `added: 2026-12-22`
- [ ] **Aviso de changelog**: nota cuando un cambio para usuarios no trae su línea, solo en repos que lo usen. `added: 2026-12-22`
- [ ] **Paquete en npm**, como trs, si el instalador con curl no basta para el equipo. `added: 2026-12-22`
- [ ] **Lo menor de las dos revisiones del proyecto** (31 dic), sin caso real todavía: los mensajes de tags no se revisan; `.docx`, `.jar` y texto en UTF-16 pasan sin nota (ya está dicho en RULES); al detener repokit con TERM su check sigue corriendo; hay dos listas de qué es una prueba (`bar.go` y `tree.IsTest`); una sesión retomada después de 7 días no recibe los checks al abrir. `added: 2026-12-31`
- [ ] **`pytest` con `--tb=line` o `no`**: con el primero el agente lee lugares sin el nombre de la prueba; con el segundo, el final de la salida. Con `native`, una nota de la excepción puede quedar como motivo. Y un mensaje de error con un letrero `====` del ancho exacto de `pytest` corta la lista de fallas. Los demás formatos dan prueba, lugar y motivo. `added: 2026-12-31`
- [ ] **Go 1.27 deja fuera macOS 12**, y repokit se actualiza solo: por eso se compila con 1.26, que recibe parches hasta que salga 1.28 (febrero de 2027). Antes de esa fecha, decidir si se suelta macOS 12 o si `update` avisa y no instala ahí. `added: 2026-12-31`
- [ ] **`swallowed-errors` en Rust lee texto, no código**: ve un `.ok();` dentro de una cadena o de un comentario de bloque, y solo deja fuera las pruebas internas si `#[cfg(test)]` empieza la línea. Sin caso real todavía. `added: 2027-01-01`
- [ ] **`swallowed-errors` en Rust, formas raras**: no se ven `Client::send(&client, request).ok();`, un cliente detrás de `or`, `or_else`, `map`, `and_then`, `into_inner` o `(*client)`, ni argumentos con más de tres paréntesis anidados. `added: 2027-01-01`
- [ ] **Una rama puede agregar `elsewhere` y el enlace roto a la vez** sin que nadie lo note. Ver si conviene una nota, como la de una entrada nueva en `allow`. `added: 2027-01-01`
- [ ] **`--json` en `docs`, `orphans` y `size`**: `gate` y `status` ya lo tienen. Cuando alguien lo necesite en un CI. `added: 2027-01-01`
- [ ] **`ci-hardening` no mira todo**: no lee `run:` con texto de un PR (`${{ github.event.pull_request.title }}`), ni `secrets: inherit`. Sin caso real todavía. `added: 2027-01-01`
- [ ] **Lo menor de la revisión de 0.2.12**: `gate --json` y `status --json` no imprimen un objeto cuando `.repokit.yml` no carga (solo el error y salida 1); `feedback list --help` toma `--help` como filtro; en un conflicto de merge `gate --all` lista tres veces cada archivo; `bunx tsc` en un config existente no lo cubre la variable de npm. `added: 2027-01-01`
- [ ] **`npx` en una carpeta junto a un workspace instalado**: si no está en los patrones de `workspaces`, cuenta como instalada y todavía puede descargar. `added: 2027-01-01`
- [ ] **Guard, formas sin caso real**: `GIT=git SUDO= env -S '${SUDO} ${GIT} push -f'` (una variable vacía y otra que no), `bash <(echo git push -f)`, `echo ... | source /dev/stdin` y `=git push -f` de zsh pasan sin aviso. También `$SUDO git push -f` cuando la variable se define en otro lado, que sí es común en scripts: ver si conviene saltarse una primera palabra que nadie sabe qué vale. `added: 2027-01-02`
- [ ] **`npm ins`, `inst` e `isntall`**: abreviaturas que npm acepta y que no cuentan como instalación al decidir si un check es pesado. `added: 2027-01-02`
