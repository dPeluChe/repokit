# repokit: Task TODO

> Lo terminado se archiva en `docs/TASK_COMPLETED/YYMM.md`.

## Auditoría 25 dic 2026

Hallazgos de una auditoría de solo lectura sobre `957be33`: nada se corrigió, y las líneas son las de ese día.

### Fallas

- [ ] **BUG-36: el gate decide si revisa `lowered-bar` con la config de la misma rama que revisa** (P0-18). `internal/hooks/gate.go:113-116` y `internal/session/session.go:300` leen la nueva y salen antes de comparar; el aviso de regla apagada ya existe en `internal/rules/branch.go:82-84` y nunca se alcanza, aunque `docs/GUIDES/RULES.md:41` lo promete. Arreglo: decidir con la config de la base y reportar siempre los cambios de `.repokit.yml`. Un proyecto que la apague a propósito verá un bloqueo en ese PR, con `allow` como salida. Listo cuando: una prueba e2e apaga la regla en una rama y el gate la bloquea y dice por qué. `added: 2026-12-26`
- [ ] **BUG-37: falta la regla de los tokens `dpat_`** (P0-18), que `hooks/.gitleaks.toml` de skills sí tiene. Va en `internal/secrets/rules.toml`. Además `Text` (`internal/secrets/secrets.go:138-149`) solo usa las reglas internas, así que una regla puesta en la config de la máquina cubre el commit y no lo que escribe un agente. Hacerlo antes de migrar un repo que use esos tokens. Listo cuando: un token sintético se detiene en el commit y en la escritura, y también uno de una regla de la máquina. `added: 2026-12-26`
- [ ] **SR-4: `lowered-bar` lee el diff con los `.gitattributes` del repo**, y un archivo marcado como binario queda sin revisar. `internal/rules/branch.go:11`. Arreglo: el mismo `gitx.NoAttributes` que ya usa el escaneo de secretos. Hoy ningún repo revisado lo tiene así por error. Listo cuando: una prueba con un `.gitattributes` da el mismo resultado que sin él. `added: 2026-12-26`
- [ ] **SR-12: un comando válido y raro hace fallar al guard** con "index out of range", y el agente queda bloqueado con un error de Go. `internal/agent/words.go:35` pide el primer valor de una lista vacía, por el estado que deja una función que siempre sale (`parse.go:396-421`). Reproducido; 0 casos en 282,591 llamadas. Arreglo: saltar lo que ya no se ejecuta, no tapar el pánico. Listo cuando: ese caso está en `guard_test.go`. `added: 2026-12-26`
- [ ] **SR-5: al guard le faltan lanzadores que flowkit sí conocía**: `caffeinate`, `stdbuf`, `gtimeout` y `doas` en `internal/agent/launch.go:10-13`. Agregarlos y escribir en `RULES.md` qué queda fuera. Uso real: 4 llamadas, todas inofensivas. Listo cuando: los cuatro tienen su caso en las pruebas. `added: 2026-12-26`

### Avisos de éxito sin haber revisado

- [ ] **Fallar cuando un gate revisó 0 archivos.** `checks: {}` da PASS sin decir que corrió 0 checks (`internal/hooks/gate.go:86-97`), mientras `repokit run` sí falla (`cmd/repokit/repo.go:74`). La auditoría encontró scripts propios de varios proyectos que salen en 0 sin leer nada. Arreglo: el gate falla con 0 checks y dice cuántos archivos vio cada uno; de paso, nombrar las líneas nuevas de `.gitleaksignore`. Listo cuando: un proyecto con `checks: {}` no recibe PASS. `added: 2026-12-26`
- [ ] **P0-11: `repokit docs` aprueba "0 paths" y las rutas rotas salen como nota.** `cmd/repokit/look.go:16-40` solo falla por links; en la raíz de un workspace, que no ve los repos de adentro, termina en ok. Se contaron 59 rutas o comandos rotos en 35 archivos de instrucciones de 94 repos, y un agente los sigue al pie de la letra. Arreglo: decir "no revisé nada" con 0, y fallar si lo roto está en `CLAUDE.md` o `AGENTS.md`, con salida para un plan u otro repo, como `YYMM.md`. Listo cuando: las dos situaciones tienen prueba y un ejemplo legítimo no falla. `added: 2026-12-26`

### Checks nuevos

Una regla nueva empieza como nota (`AGENTS.md`).

- [ ] **Señalar scripts que cierran procesos por nombre o por puerto** (P1-8) en `package.json`, Makefile y `scripts/`: el guard detiene a un agente que lo escribe, no a un script que lo trae dentro. Visto en 5 proyectos; puede cerrar el trabajo de otra sesión. La nota sugiere guardar el PID. Listo cuando: marca `pkill -f` y el cierre por puerto, y no un `kill` del PID propio. `added: 2026-12-26`
- [ ] **Señalar jobs de CI sin `timeout-minutes`** (P0-13): faltan en 40 de 169 jobs revisados, y sin él un job colgado dura hasta 6 horas. Listo cuando: el gate avisa del job nuevo sin límite, y los dos workflows de este repo lo tienen (sugerido: 10). `added: 2026-12-26`
- [ ] **Un turno compartido para builds pesados** (P0-5). Cuando coinciden cuatro o más en una Mac, cargo pasa de 44 a 172 s y `xcodebuild` de 43 a 269 s. Idea ya probada en un `scripts/throttle.sh`: un candado por usuario con `lockf` y prioridad baja con `taskpolicy -c utility`. Arreglo: que un check pueda pedir turno en `.repokit.yml`, sin efecto en CI ni donde falten esas herramientas. Listo cuando: dos `repokit run` pesados hacen fila, el segundo dice qué espera y un proceso muerto no deja el candado tomado. `added: 2026-12-26`
- [ ] **El mensaje de `git branch -D` debe dar el comando completo.** Es la causa principal de 440 bloqueos en 99 sesiones, casi siempre tras un squash. Desde la 0.2.5 ya nombra `repokit janitor` (`internal/agent/git.go:120`), pero no `repokit janitor --apply`, que es lo que borra las ramas ya integradas. Listo cuando: el mensaje lo trae y una prueba lo fija. `added: 2026-12-26`

### Release

- [ ] **P2-22: el release publica sin correr pruebas.** `.github/workflows/release.yml` compila y publica al recibir el tag: la 0.2.5 salió 40 s antes de que terminara el CI de ese commit, y cada máquina se actualiza sola en un día. Arreglo: `go test ./...` antes de publicar (20 a 25 s). Listo cuando: un tag con una prueba rota no publica nada. `added: 2026-12-26`

### Decidir antes de tocar

- [ ] **Alcance de dos reglas**: si borrar la config del linter o un workflow de CI cuenta como `lowered-bar`, y si el guard debe cubrir otras herramientas del agente que también corren comandos. Listo cuando: la decisión está en `RULES.md`. `added: 2026-12-26`

## Salida de flowkit

- [ ] **Migrar los repos**: uno propio, uno de equipo y después el resto, con `repokit clean`. `added: 2026-12-22`
- [ ] **Quitar los hooks globales de flowkit** (`repokit clean --machine`) cuando no quede ningún repo que los necesite. `added: 2026-12-22`
- [ ] **Lo que sigue en flowkit** (workspace-health y los escáneres; `janitor`, `docs` y el check de changelog ya tienen reemplazo): cada pieza pasa a su skill o se retira. `added: 2026-12-22`

## Ideas

- [ ] **`janitor` en muchos repos a la vez**: medido el 23 dic, 2,412 ramas locales en 246 repos. `added: 2026-12-23`
- [ ] **Windows**: solo no compila `internal/update` (`Setsid`), pero también falta encontrar el `sh` de Git, instalador, reemplazar el `.exe` en uso, que el guard lea PowerShell y CI. Cuando alguien del equipo lo necesite. `added: 2026-12-22`
- [ ] **Aviso de changelog**: nota cuando un cambio para usuarios no trae su línea, solo en repos que lo usen. `added: 2026-12-22`
- [ ] **Paquete en npm**, como trs, si el instalador con curl no basta para el equipo. `added: 2026-12-22`
