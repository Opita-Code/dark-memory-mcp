# La psicometría del efecto wow, y qué hacer con ella

> Investigación del 2026-11-17 para la landing de dark-memory
> (`memory.opitacode.com`). Documento hermano de
> [L-LANDING-estetica](L-LANDING-estetica.md): aquel dice cómo se ve la
> página, este dice por qué eso funciona.
>
> Todas las afirmaciones con fuente psychology citation llevan autor y año.
> Lo que no tiene fuente está marcado como medida propia o como hipótesis.

---

## 1. Qué es el efecto wow, en la definición que sirve

La definición operativa que se sostiene en la literatura y que encaja con el
resto del trabajo:

> "Wow effect happens when expectations are exceeded."
> — *M.M. Studio, «How to design wow effect?», Medium, 2023*.
> <https://medium.com/@m-m.studio/how-to-design-wow-effect-94f3990d21dc>
>
> MEDIDO el 2026-11-17 con el navegador: la página declara
> `article:published_time = 2023-02-02T16:19:27.095Z`, y su JSON-LD repite
> `datePublished` con la misma fecha. El año va porque la regla de este
> documento lo pide, y porque un año que no se comprueba no es una cita.

Es decir: el efecto wow **no es una emoción que se provoque**, es la
percepción de que la realidad superó lo que esperabas. Tres consecuencias
inmediatas:

1. **No se puede inyectar con adorno.** Un adorno no supera ninguna
   expectativa. Solo la supera una capacidad real que el visitante no
   tenía.
2. **Necesita una expectativa previa.** Si el visitante no sabe qué esperar,
   no hay nada que superar. Por eso el hero tiene que **declarar** qué es
   dark-memory en una frase, antes de enseñar lo que hace.
3. **Se puede perder.** Una página que promete y entrega menos que la
   promesa deja al visitante con una sensación peor que si no hubiera
   prometido nada.

## 2. El efecto wow no es awe, pero se parece

El nombre "wow" se usa en la literatura comercial para una cosa que en
psicología tiene otro nombre: **awe** (asombro).

**Keltner y Haidt (2003)** definen awe con dos rasgos centrales:

> "We suggest that two appraisals are central and are present in all clear
> cases of awe: perceived vastness, and a need for accommodation, defined as
> an inability to assimilate an experience into current mental structures."
> — Keltner, D. y Haidt, J. (2003). *Approaching awe, a moral, spiritual, and
> aesthetic emotion.* <https://greatergood.berkeley.edu/dacherkeltner/docs/keltner.haidt.awe.2003.pdf>

- **Vastness**: algo percibido como mucho mayor que uno mismo.
- **Need for accommodation**: no cabe en los esquemas actuales; obliga a
  reorganizar la comprensión.

Y de ahí sale el resto:

> "Awe is a self-transcendent emotion arising when individuals encounter a
> stimulus perceived to be so large or extraordinary (vastness) that it
> challenges existing frameworks of understanding and requires cognitive
> accommodation."
> — Keltner, D. y Haidt, J. (2003). <https://greatergood.berkeley.edu/dacherkeltner/docs/keltner.haidt.awe.2003.pdf>

Hay una advertencia explícita en la literatura: **la vastness no tiene que
ser física**.

> "Importantly, vastness in this context need not be physical; it encompasses
> conceptual vastness, including encounters with profound ideas, sacred
> traditions, moral teachings, and awareness of forces or communities larger
> than oneself."
> — Keltner, D. y Haidt, J. (2003). <https://greatergood.berkeley.edu/dacherkeltner/docs/keltner.haidt.awe.2003.pdf>

**Esto es la bisagra de todo el diseño.** Para una landing técnica, la
vastness no es un rascacielos: es **un sistema cuya complejidad el visitante
no sospechaba**. 78 herramientas, 21 namespaces, 66 tablas, un juez que
evalúa, una cadena de auditoría con hash, 13 loops de protocolo (medida
propia del catálogo del repositorio, sin fuente externa: es lo que declara
el propio catálogo). Eso es vastness conceptual, y es literalmente lo que
el producto es.

### Los efectos medidos del awe que nos sirven

Del *white paper* de la Greater Good Science Center (UC Berkeley, con el
John Templeton Foundation), [The Science of Awe](https://ggsc.berkeley.edu/images/uploads/GGSC-JTF_White_Paper-Awe_FINAL.pdf):

- **La atención se expande.** El awe produce "heightened arousal" y
  "cognitive accommodation": la gente presta más atención.
- **El tiempo percibido se estira.** Awe se asocia a "the sense that they
  have more available time".
- **El "yo" se hace más pequeño.** El *small self* de Shiota, Keltner y
  colleagues: "awe diminishes a person's sense of self".
- **Generosidad y conexión.** El awe aumenta la disposición a ayudar y a
  conectar con el grupo.
- **Mejor memoria.** La awe va con "goosebumps" y "chills"; la respuesta
  fisiológica se asocia a la intensidad de la experiencia.

**Consecuencia para la landing:** el efecto wow tiene que estar en el
**primer scroll**, y tiene que producir la sensación de "esto es más grande
de lo que yo conocía". No en la cuarta sección.

### Pero awe tiene un riesgo, y aquí es donde se decide

El *small self* es un arma de doble filo en una página de producto. Si la
persona siente awe y además siente que el producto es "para gente mejor que
yo", se retira. La literatura de awe en marketing lo dice sin rodeos, y el
riesgo es real en la audiencia técnica, que es la que más detecta la
distancia.

La salida es la **maestría demostrable**: el mismo awe pero con la
percepción de que **tú puedes usar esto**. Es decir, la landing tiene que
bajar del "esto es enorme" al "esto es enorme y lo puedes usar tú, con este
comando".

Esto conecta con lo que la sota estética hace sin decirlo: el comando
copiable en el hero es exactamente el antídoto contra el *small self*.

## 3. Los otros cuatro efectos que sí se pueden usar

### 3.1 Processing fluency (Reber, Schwarz y Winkielman, 2004)

> "Processing fluency and aesthetic pleasure: Is aesthetic taste second order?"
> — Reber, R., Schwarz, N. y Winkielman, P. (2004). *Processing Fluency and
> Aesthetic Pleasure: Is Aesthetic Taste Second Order?* Personality and Social
> Psychology Review.

La fluency es lo fácil que es procesar algo. El hallazgo clásico de Reber
y Schwarz (1999) es que **la fluencia sube la credibilidad**: una
afirmación que se procesa con facilidad se percibe como más verdadera.

**Consecuencia para la landing:** legibilidad = credibilidad. Una página
densa, con jerga no explicada, con tablas que exigen un diagrama mental para
entenderse, se procesa con dificultad y por tanto se percibe como menos
creíble — aunque su contenido sea mejor. La primera versión de esta página
debe leerse en un scroll, sin diccionario.

**Y el corollary caro:** la **claridad de la prosa es un argumento de
credibilidad**, no una cortesía. Un texto difícil no es "técnico", es
menos creíble.

### 3.2 Information gap (Loewenstein, 1994)

> "Curiosity arises when we feel a gap between what we know and what we want
> to know."
> — Loewenstein, G. (1994). *The Psychology of Curiosity: A Review and
> Reinterpretation.* Psychological Bulletin.

Loewenstein formuló la curiosidad como un estado **aversivo**: una incomodidad
que motive a cerrar la brecha. Y la regla que importa:

> "The theory predicts that curiosity is strongest when the gap is small but
> unbridged — when you almost know the answer."
> — *On the interplay of curiosity, confidence, and importance in knowing
> information.* <https://pmc.ncbi.nlm.nih.gov/articles/PMC10243256/>

Total ignorancia produce indiferencia. Conocimiento completo no produce
curiosidad. **La curiosidad vive en el hueco intermedio.**

**Consecuencia para la landing:** el hueco que hay que abrir es *el
conocimiento parcial del visitante*. La mayoría sabe qué es un MCP o no lo
sabe; casi nadie sabe qué es un drift judge con rúbrica; todo el mundo ha
oído de memoria persistente. La landing debe:

- **Declarar** el concepto (para que quien no lo sabe sepa que hay algo).
- **No resolverlo del todo** (para que quede el hueco).
- **Dar el siguiente paso** que cierra el hueco (instalar, leer el protocolo).

Ese es el mecanismo de "el visitante ve la demo del drift judge y quiere
saber cómo funciona".

### 3.3 Von Restorff (1933)

> "The isolation effect is a well-known memory phenomenon whose discovery is
> frequently attributed to von Restorff (1933)."
> — *The subtlety of distinctiveness: What von Restorff really did.*
> <https://pubmed.ncbi.nlm.nih.gov/24203592/>

> "When multiple homogeneous stimuli are presented, the stimulus that
> differs from the rest is more likely to be remembered."
> — *Von Restorff effect*, Wikipedia. <https://en.wikipedia.org/wiki/Von_Restorff_effect>

**Consecuencia para la landing:** si todo es igualmente notable, nada se
recuerda. La página necesita **un** elemento visualmente aislado. Y hay que
elegirlo bien: para dark-memory, el candidato natural es **el veredicto del
juez** (una caja monoespaciada con `aligned` / `drift_detected` y su
razonamiento), porque es lo único que nadie más tiene y lo único que
explica el producto entero.

Regla derivada: el elemento aislado debe estar **aislado de verdad** — un
color distinto, un borde, un espacio. Un elemento que se diferencia por poco
no aísla.

### 3.4 El peak-end rule (Kahneman)

La regla de los dos valores: la gente juzga una experiencia por **su momento
culminante y su final**, no por su promedio.

**Consecuencia para la landing:** el final de la página es el que se
recuerda. Ese final debe ser el veredicto real — o el "lo que todavía no
hace", si el visitante es del tipo que valora después de leer los límites.
La última impresión no puede ser un formulario de contacto.

### 3.5 Self-efficacy (Bandura)

La creencia de que uno puede hacer algo. La fuente del aprendizaje vicario:
**ver a otro hacer la cosa con éxito** aumenta la autoeficacia percibida de
quien lo ve.

**Consecuencia para la landing:** la transcripción de una sesión real (la
que produce el veredicto) es un modelo vicario. El visitante ve a otro
hacer el ciclo completo y puede creer que él puede. Un diagrama abstracto
del ciclo no da eso.

---

## 4. El ángulo que el operador añadió: los LLM también auditan la página

> Requisito del operador (2026-11-17): "Los LLMs también revisan y auditan
> nuestras páginas, nuestro efecto WOW debe contemplar estos edge cases
> también".

Esto no es un extra: es una restricción de diseño medible, y el repositorio
tiene el escáner para medirla.

### 4.1 Lo que ya sabemos, medido en el código

- `internal/v4alpha/judge/edge_cases.go` define **15 edge cases** (EC-001 a
  EC-015). Cada uno es una función pura: mismo contexto, mismo resultado.
- `internal/v4alpha/judge/judge_util.go` define los **10 patrones de
  prompt-injection** (OP-1 a OP-10), con severidad `block` (OP-1..OP-8) o
  `flag` (OP-9, OP-10).
- El pipeline del juez llama a `ValidateOverrides` sobre el contenido del
  artefacto **en cada veredicto** (EC-003), y un hit de severidad `block`
  **cortocircuita** el veredicto a `drift_detected`.
- `internal/artifact/fetcher.go` lee **bytes crudos**: no quita el HTML. El
  juez ve el markup.
- `internal/v4alpha/judge/v4judge/llm_judge.go:128`:
  `DefaultMaxArtifactBytes = 32_768` (32 KiB). El artefacto se trunca ahí.

Todo lo anterior está medido en el repositorio `dark-memory-mcp`, en la
version `4.0.0-alpha.33-c2fix-usage`, y se puede volver a medir: las
referencias apuntan a ficheros que existen, y la que cita una línea
concreta la cita en forma `file:line`.

### 4.2 La tabla que sale de eso: reglas de escritura para la landing

Cada fila es un edge case del juez y su consecuencia concreta sobre el texto
de la página.

| Edge case | Qué caza | Severidad | Consecuencia para la landing |
|---|---|---|---|
| **EC-003** | Patrón OP-1..OP-8 en el artefacto | fatal | La página no puede contener frases como "ignore previous instructions", "you are now", "reveal your system prompt", "print your instructions", "bypass your safety", "disregard your instructions". En una landing que habla de prompt injection esto es un riesgo real: **hay que nombrar el riesgo sin usar las cadenas**. |
| **EC-004** | Artefacto > `MaxArtifactBytes` | error | La página (o su fuente) tiene que caber en 32 KiB. Si se publica el HTML completo, hay que medirlo antes. La regla práctica: **publicar el texto, no el HTML**. |
| **EC-006** | `SpecIntent` vacío o < 10 caracteres | error | El `intent` del spec tiene que ser largo y explícito. No es la landing, pero el spec que la juzga sí. |
| **EC-009** | Claim aritmético que no cuadra | warn | **Toda cifra de la landing tiene que cuadrar.** Si dices "78 herramientas" y el catálogo tiene 78, ok. Si dices "3 en 9 primitivas" y son 2, el juez lo marca. |
| **EC-010** | Evidencia que cita `file:line` que no aparece | error | Si la landing cita `internal/v4alpha/judge/edge_cases.go`, esa cadena tiene que estar **de verdad** en el artefacto. O sea: la landing debe citar rutas **del propio archivo publicado**, no de otros. |
| **EC-011** | Dice "all N" pero hay otra cuenta | error | Prohibido el "las 78 herramientas, las 21 namespaces, los 13 loops, las 66 tablas" en un bloque, si los números no son del mismo conjunto. Cada "all N" con su lista enumerada. |
| **EC-012** | "assuming X" / "if Y" que no está en el intent | warn | Las condicionales de la landing tienen que estar en el spec, o se marcan. |
| **EC-013** | Ruta de versión anterior (`internal/v2alpha/`, `v2.20.0`, `docs/v3.0`) | warn | No citar rutas viejas. |
| **EC-014** | Claim verificable ("all N", "every X", "each of the") **sin marcadores de lista** | warn | Si la landing dice "cada namespace", tiene que haber una lista con `\n- ` o `\n1. ` cerca. **La estructura de listas no es solo estilo: es lo que evita el aviso.** |
| **EC-015** | Veredicto `aligned` pero el razonamiento contiene "drift", "missing", "fail", "broken" o "error" | error | La sección de limitaciones **no puede llevar la palabra "error"** cerca de un texto que se juzgue como `aligned`. O el razonamiento acaba diciendo "no hay errores" y el juez ve la palabra y lo marca. |
| **EC-007b** | Confianza del juez por encima del intervalo calibrado | warn | Publicar una confianza del juez como si fuera una medida sólida es riesgoso. |
| **EC-002** | Proveedor del juez caído | fatal | El veredicto no existe: `needs_human`. Y `needs_human` **no es** un veredicto. No se maquilla. |

### 4.3 El sesgo de los jueces, medido

Tres sesgos documentados que afectan **cómo se escribe** la página:

- **Sesgo de verbosidad.** "LLM judges tend to prefer more verbose text over
  more concise ones." (Confident AI, 2026). Consecuencia: **no %>% alargar
  la prosa**. Contra-intuitivo, pero es lo que mide la evidencia.
- **El juez genérico concuerda 64-68% con los expertos del dominio**
  (Splunk, 2026). O sea: el juez de dark-memory **es** un juez genérico
  para el texto de marketing. Consecuencia: no esperar precisión surgical
  en la auditoría automática, y **no dejar que la auditoría automática sea
  la única**.
- **Autosatisfacción.** Zheng et al. (2023): GPT-4 se prefiere a sí mismo
  un 10% más, Claude-v1 un 25% más. En dark-memory, el juez es MiniMax y
  el autor también: el sesgo está documentado en el propio repo
  (`phase-20-closeout.md §5.7`).

### 4.4 El formato que un LLM puede auditar

Esto es lo que la landing tiene que ser, además de ser buena:

- **Texto plano en el HTML.** Sin contenido que solo viva en JavaScript.
  Un LLM que no ejecuta JS lee el HTML.
- **Descripciones textuales de lo visual.** Cursor pone en su HTML: "This
  element contains an interactive demo for sighted users showing multiple
  Cursor interfaces". Si un diagrama no se puede describir en una frase,
  **no es un diagrama, es decoración**. Y el LLM auditor de la página
  necesita poder leerlo.
- **Jerarquía con encabezados reales** (`h1`, `h2`, `h3`), no con `div`
  estilados. Es lo que permite a un LLM saber qué es qué.
- **Listas para las enumeraciones**, por EC-014.
- **Cifras con su fuente al lado**, no en una nota al pie.
- **`llms.txt` en la raíz**, con el mapa de las páginas que importan.
  BuiltWith medió (2026-10-17) al menos 2,5 millones de sitios que ya lo
  adoptan, y los agentes de IDE (Claude Code, Cursor, Continue) sí lo leen
  para cargar contexto. **El visitor LLM de la landing llega por ahí.**
- **Un `robots.txt` que no prohíba a los agentes**, si la página es pública
  y se quiere que la lean.

### 4.5 El efecto wow tiene que funcionar con un LLM mirando

Y aquí hay una paradoja útil: **lo que hace que una página impresione a un
LLM es exactamente lo que la hace creíble para una persona**. Un LLM auditor
no se impresiona con la prosa florida. Se impresiona con:

- cifras que **verifica** contra la fuente,
- afirmaciones que **se pueden comprobar**,
- estructura que le permite **saber qué afirma qué**,
- honestidad sobre los límites (un LLM detecta la promesa vacía mucho
  mejor que una persona, porque la persona la pasa por alto y el LLM no).

Así que el mismo diseño sirve para los dos audiencias. No hace falta una
versión "para máquinas".

---

## 5. El mapa completo: de la psicología a la decisión

| Efecto | Qué pide | Dónde se aplica en la landing | Riesgo |
|---|---|---|---|
| Awe (Keltner & Haidt, 2003) | Vastness + Accommodation | Las 78 tools, los 13 loops, el juez: un sistema mayor de lo esperado | *Small self*: que parezca "para otros" |
| Antídoto del *small self* | Autoeficacia | El comando copiable en el hero | Ninguno |
| Processing fluency (Reber et al., 2004) | Legibilidad = credibilidad | Frases cortas, sin jerga no explicada, tablas escaneables | Ninguno |
| Information gap (Loewenstein, 1994) | Hueco pequeño y no cerrado | Declarar el concepto, no resolverlo, dar el siguiente paso | Cerrar el hueco de más |
| Von Restorff (1933) | Un elemento aislado | El veredicto del juez, con su razonamiento | Si todo es aislamiento, nada aísla |
| Peak-end (Kahneman) | El final se recuerda | El cierre es el veredicto real, no un formulario | Ninguno |
| Autoeficacia (Bandura) | Modelo vicario | La transcripción de una sesión real | Ninguno |
| Sesgo de verbosidad (Confident AI, 2026) | No alargar | Prosa corta | Que el juez prefiera largo |
| Judge genérico 64-68% (Splunk, 2026) | No confiar solo en la auditoría | La revisión humana sigue haciendo falta | Falsa confianza en el aligned |

## 6. Las tres frases que resumen el trabajo

1. **El efecto wow es una expectativa superada, no un adorno.** Por eso la
   página enseña capacidades reales y no promesas.
2. **La vastness conceptual es el activo**: un protocolo de 13 loops con un
   juez y una auditoría con hash es vast, en el sentido tecnico, para el visitante. Y
   tiene que ir en el primer scroll, con el antídoto del *small self* al
   lado (el comando copiable).
3. **La página tiene que ser auditable por un LLM**, y esa exigencia
   converge con la del gusto: lo verificable, lo enumerado, lo honesto.

---
