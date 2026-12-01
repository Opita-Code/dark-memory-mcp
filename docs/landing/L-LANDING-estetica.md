# La estética sota de una landing técnica, y qué se aprende mirando las mejores

> Investigación del 2026-11-17 para diseñar la landing de dark-memory
> (`memory.opitacode.com`). El objetivo NO es "que quede bonita": es que la
> página enseñe, con su propia forma, lo que el producto es capaz de hacer.
>
> Método: se leyeron landing pages reales de la sota (las que están en
> producción, con su tráfico) y se anotaron sus decisiones estructurales. Las
> cifras de auditoría de aquí son de fuentes con fecha. Lo que no se pudo
> medir está marcado como tal.

---

## 1. Lo que hacen las mejores, medido sobre landing reales

Se leyeron cinco. Las cinco son de productos técnicos que venden a gente que
programa, que es exactamente el público de dark-memory.

| Landing | Lo que hace | Qué se aprende |
|---|---|---|
| **Linear** | Hero con tres "Fig 0.1 / 0.2 / 0.3" numerados. La interfaz real en vivo en el hero. Testimonios con nombre, cargo y empresa (Karri, Nik Koblov). "Powering 50.000 product teams". | Numerar los principios los convierte en un sistema. Y un producto real en el hero vale más que una captura: se ve funcionando. |
| **Vercel** | "Built for the future. Available today." Los testimonios citan el uso real (Notion: millones de conversaciones al día). `vercel deploy --temporary` despliega SIN cuenta. | La promesa y la disponibilidad en la misma línea. Y quitar la barrera de entrada es más potente que un botón grande. |
| **Cloudflare** (docs) | Cada bloque tiene **un comando copiable** (`cf d1 --help`, `npm create cloudflare@latest`). Enseña el producto usándolo, no describiéndolo. | El comando ejecutable es la prueba. Un bloque = una cosa que puedes hacer AHORA. |
| **Cursor** | Demos con **descripción textual explícita** de lo que se ve ("This element contains an interactive demo showing multiple Cursor interfaces"). Terminal real con el comando de instalación. Testimonios de Nombrados (Jensen Huang, Karpathy). | La descripción textual del demo es el mismo patrón que el que necesita una página auditada por un LLM. |
| **uv** (Astral) | "An extremely fast Python package manager". El gráfico de benchmark es la primera imagen. La instalación es un `curl` de una línea. | La cifra comparativa es el argumento. Una cifra que el visitante puede comprobar. |

### El patrón que las cinco comparten

**Enseñar el producto en su propio lenguaje, en el primer scroll, sin pedir
permiso.** No hay una sección de "características". Hay un comando, una
terminal, un gráfico de benchmark, una interfaz corriendo.

Las cinco tienen además una cosa que las cuatro primeras no tienen:
**una prueba de que el número es verdad.** uv pone el benchmark. Linear
nombra a los clientes. Cloudflare da el comando. Vercel da la cifra de
tráfico. Cursor da el nombre de la persona.

---

## 2. La decisión estética de fondo: oscuro, y por qué

La concordancia es alta entre las fuentes revisadas: **las landing de
herramientas para desarrolladores van en oscuro**, y la razón que se repite
no es estética sino de continuidad:

> "Las herramientas para desarrolladores se inclinan al oscuro porque los
> editores de sus usuarios son oscuros, y así el sitio de marketing se
> siente continuo con el entorno donde vive el producto."
> — *SaaS Landing Page Design Patterns*, adminlte.io, 2026.

> "Consider a dark theme. Many developer audiences work in dark mode, and a
> dark palette can make product screenshots stand out."
> — *12 Tech and SaaS Website Examples*, Framer, 2026.

En nuestro caso hay un argumento adicional y más fuerte: **dark-memory se
usa en una terminal**. Un sitio claro obliga a un salto visual entre la
terminal y la página. Uno oscuro es la continuación de la pantalla en la que
ya estás trabajando.

**Consecuencia de diseño:** la paleta no puede ser "oscuro genérico de
plantilla". La sota que se revisó en Framer coincide en lo que hace que un
oscuro se lea como caro: **restricción, no efectos**. Jet (Framer) "se apoya
en la restricción en lugar de en los efectos: el tipo de oscuro contenido
que simplemente se lee como caro".

Es decir: el efecto "wow" en una landing técnica de la sota **no viene del
efecto visual**, viene de que lo que se ve sea real.

---

## 3. Lo que el efecto wow tiene que undeniable

Este es el punto central, y es la diferencia entre una landing que se
escucha y una que convence.

> "Wow effect happens when expectations are exceeded."
> — *M.M. Studio, «How to design wow effect?», Medium*.
> <https://medium.com/@m-m.studio/how-to-design-wow-effect-94f3990d21dc>

La definición es operativa: el efecto wow es **una expectativa superada**.
Eso significa que **no se puede provocar con adorno**, porque el adorno no
supera ninguna expectativa: la landing que promete mucho y entrega un
gradiente animado no supera ninguna expectativa del visitante técnico, que
ya ha visto mil gradientes animados. Solo la supera **una capacidad real que
el visitante no tenía**.

### La diferencia entre "teaser" y "prueba"

| | Lo que hace | Qué le pasa al visitante |
|---|---|---|
| **Teaser** | "El juez compara tu entrega con lo que pediste." | "Ya lo he oído." |
| **Prueba** | "El juez comparó este diff con esta spec. Veredicto: `drift_detected`, 0.99. Cita la ruta exacta que se desvió." | "Ese veredicto no me lo han contado en ninguna otra landing." |

Lo segundo supera la expectativa porque es **específico, verificable y
inesperado a la vez**. Y además cumple la ley de LUCIDEZ R6 (declarar
desconocidos) y R3 (causa raíz sobre síntoma): una página que enseña el
detalle del fallo convence más que una que enseña el éxito.

### La evidencia que dark-memory puede enseñar (y es real)

El repositorio tiene material medido que ninguna landing de IA publica:

- **Un veredicto con su razonamiento.** El juez escribe por qué drifted, y
  cita la ruta.
- **Un juez que se puede equivocar y lo admite.** La fase 20 del protocolo
  documenta que la rúbrica encontró cuatro defectos reales en un ciclo.
- **Una cadena de auditoría con hash.** `audit_verify` comprueba la cadena
  HMAC contra el keyring.
- **Una biblioteca que se declara no cableada.** `phase-20-closeout.md §1`
  dice, con fecha, que la fase 20 se cerró con cero llamadores en producción.
- **Un guard que rompe el build.** `v4_status_consistency_test.go` falla si
  el documento de estado se contradice con el código.

Eso último es el activo más fuerte de la página: **una landing cuyo propio
contenido está vigilado por un test**. Es la misma idea que el
`v4-status.md` del README, y es lo que la sota llama "proof" y la
psicometría llama "confianza en el mensaje" (sección de psicometría).

### La forma de esa evidencia

Cloudflare y uv Use **un comando por bloque**. Para dark-memory el
equivalente no es un comando de shell (aunque también vale) sino **una
transcripción real de una sesión**, con sus entradas y sus salidas:

```
> dark_memory_vibe_spec({vibe_case: "C1", tasks: [...]})
> dark_memory_vibe_publish({artifact_ref: {kind: "file", path: "..."}})
veredicto: drift_detected (0.99)
  el veredicto cita: "el artefacto manda a /tmp/build, que no esta en el
  workspace del proyecto"
```

Eso es simultaneously **una demostración** (lo que hace), **una prueba**
(el resultado es concreto) y **una invitación** (el visitante puede
reproducirlo). Y ocupa poco espacio, lo que importa por el límite del juez
(sección de auditoria por LLM).

---

## 4. La sota estética, en decisiones concretas

De lo anterior sale una lista de decisiones que se pueden tomar una por
una. Cada una con su razón.

### 4.1 Tipografía

- **Una familia monoespaciada para todo lo que es código, comandos,
  veredictos y cifras.** Es lo que separa "esto es una cita real" de "esto
  es un texto". En la sota: la terminal de Cursor, los bloques de
  Cloudflare, los `$ uv init` de uv.
- **Una familia de texto (sans) para la prosa.** La sota revisada usa
  sans con una serif de contraste en algunos casos, pero el patrón dominante
  para herramienta técnica es sans + mono, y nada más.
- Las **cifras siempre en monoespaciada o con tabular figures**: una cifra
  que se mueve al tabular se ve falsa.

Ojo: el repositorio ya tiene una decisión tipográfica en el sitio de la
marca (`fraunces-variable.woff2`, `inter-variable.woff2`, `jetbrains-mono-variable.woff2`).
La landing de dark-memory puede reusar la misma mono, y la sans, para que
las dos superficies se lean como una casa y no como dos productos.

### 4.2 Color

- **Fondo oscuro, un acento, y el resto en escala de grises.** La sota
  coincide: "monochrome palette keeps code snippets, metrics, and workflow
  visuals legible" (Codexa, Framer).
- **El acento se usa para lo que es de la marca y para lo accionable**, no
  para decorar. Si todo es acento, nada es acento.
- **El color nunca es la única señal.** Un veredicto `drift_detected` tiene
  que leerse por la palabra, no solo por el rojo: quien no distinga el rojo
  (y quien lo lea con un LLM) tiene que entender lo mismo.
- El **estado de un artefacto** (pending / aligned / drift / needs_human)
  necesita una escala de grises + un acento, no cuatro colores. Cuatro
  colores son cuatro Things que mantener y cuatro cosas que pueden
  contradecirse.

### 4.3 Retícula y ritmo

- **Una columna de lectura estrecha** para la prosa y **una ancha** para el
  código y los diagramas. Es el patrón de las sota: la landing tiene dos
  "modos" y ambos conviven.
- **Mucho aire entre secciones, poca densidad dentro de ellas.** La
  restricción (sección 2) es también una cuestión de espacio en blanco.
- **Alineación a la izquierda, ragged right.** Un texto justificado en
  pantalla se ve roto.

### 4.4 Movimiento

- **Poca animación, y con propósito.** El dato de NN/g que se cita en la
  literatura de 2020 y que se repite en 2026: las animaciones deben ser
  sutiles, rápidas y útiles. Una animación que decora es una animación que
  resta.
- **La animación puede ENSEÑAR**: el ciclo del vibe-loop (spec → trabajo →
  artefacto → juez → veredicto) se puede recorrer con un paso. Eso es
  movimiento con propósito: explica la mecánica.
- **`prefers-reduced-motion` respetado.** No es un detalle: es la diferencia
  entre una página que cuida y una que presume. Y un LLM auditor que revise
  la página lo va a marcar si falta.

### 4.5 La jerarquía del scroll

El orden que se deduce de las cinco landings y de la psicometría:

1. **Hero**: qué es, en una frase, + la prueba más fuerte (un comando, un
   veredicto, una cifra).
2. **El problema**, con el caso concreto (el lunes/martes del README). En
   palabras del visitante, no del producto.
3. **Qué hace**, en bloques de una capacidad, cada uno con su comando o su
   salida real.
4. **La evidencia**: veredictos reales, la cadena de auditoría, el guard que
   rompe el build.
5. **Instalación**: 5 líneas, por host.
6. **La autenticación**: tu cuenta, tu token, tu keyring.
7. **Lo que todavía no hace**: con fecha y con fuente.
8. **El protocolo** (13 loops), con la nota de que la fase 20 se cerró sin
   llamadores.

La sección 7 parece la menos vende y es la que más convence a un lector
técnico, porque es la única que no promete.

---

## 5. Lo que NO se va a hacer, y por qué

Esto es tan parte del diseño como lo que sí se hace. La sota revisada
coincide en la warning: una landing que "se ve bien pero no hace nada" es
un peaje, no una página.

- **Sin animación de fondo, sin vídeo looping, sin partículas.** No
  superan ninguna expectativa: las superan hacia abajo, porque consumen
  atención y CPU.
- **Sin captura de pantalla decorativa.** Si el producto se puede enseñar en
  vivo, la captura es una versión peor.
- **Sin testimonial anónimo.** "— John, desarrollador" no vale nada. La
  sota lo dice: los testimonios vagos tienen poca credibilidad.
- **Sin número sin fuente.** Cada cifra de la página lleva su archivo o su
  fecha. Sin eso, la página es una afirmación sin respaldo y el LLM auditor
  la va a marcar como alucinación (sección de auditoria por LLM).
- **Sin sección de "características".** Las características son la forma
  que toma la lista cuando no se ha encontrado la prueba.

---

## 6. Resumen operativo

Cinco decisiones, y de cada una, su fuente:

1. **Oscuro, restringido, sin efectos.** Porque la audiencia vive en
   terminales, y porque la restricción es lo que hace que un oscuro se lea
   como caro (Framer, adminlte.io 2026).
2. **El hero enseña el producto real**, con un comando o un veredicto real.
   Cloudflare, uv, Cursor, Linear: las cuatro.
3. **Cada bloque es una capacidad, con su prueba ejecutable.** El patrón de
   Cloudflare (un comando por bloque).
4. **La sección de limitaciones va, con fecha y fuente.** Es el activo
   diferencial de dark-memory y lo que la sota llama "proof".
5. **Cero promesas sin número verificable.** La landing es auditada por un
   LLM además de por una persona, y un LLM detecta la afirmación sin
   respaldo.

### Las fuentes leídas el 2026-11-17

Las cinco landings del apartado 1, y las dos referencias de patrones que se
citan:

| Fuente | Qué se le |
|---|---|
| **Linear** | La numeración de principios y el producto real en el hero |
| **Vercel** | La promesa y la disponibilidad en la misma línea, y el despliegue sin cuenta |
| **Cloudflare** (docs) | Un comando copiable por bloque |
| **Cursor** | La descripción textual del demo y el terminal real |
| **uv** (Astral) | La cifra comparativa como argumento |
| **Framer** | El oscuro restringido, que es lo que lo hace leer como caro |
| **adminlte.io** | La continuidad con el editor oscuro del usuario |

Todas leídas el 2026-11-17. Las cifras que se citan de ellas llevan su
fecha, porque una cifra sin fecha no se puede comprobar.

---
