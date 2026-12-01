# La síntesis: los tres efectos, mezclados, con la tecnología que los demuestra

> El documento que junta las tres opiniones por perfil con la estética y con
> la psicometría, y que además contesta a la pregunta que faltaba: con qué
> tecnología se demuestra el uso de dark-memory, en vez de describir lo que
> dark-memory es.
>
> [La estética](L-LANDING-estetica.md) · [La psicometría](L-LANDING-psicometria.md) ·
> [Quien no programa](L-LANDING-perfil-nocoder.md) ·
> [Quien programa poco](L-LANDING-perfil-lowcoder.md) ·
> [Quien diseña sistemas](L-LANDING-perfil-arquitecto.md) ·
> [El índice](INDICE.md)

## QUE ES ESTE DOCUMENTO

Una síntesis, con la mezcla resuelta. Los cinco documentos anteriores dicen
cosas distintas y, entre los cinco, dejan tres cosas sin decidir: qué se ve
primero, cómo se mezclan los efectos, y qué hace el visitante en la página.

Este documento decide las tres. Y añade una cuarta cosa que ninguno de los
cinco tenía: **la tecnología que demuestra el uso**. Porque hasta ahora los
tres efectos se deducen de lo que dark-memory *es*, y un efecto que se deduce
de una lista de capacidades no impresiona a nadie: impresiona una cosa que se
ejecuta delante del visitante y tarda menos que su propio anuncio.

La tesis que lo sostiene, en una frase: **la IA se equivoca igual que siempre,
pero aquí su equivocación no se propaga en silencio**. Todo lo demás que
siga en este documento es la consecuencia de esa frase.

## LA PREMISA, CORREGIDA

### Lo que la premisa dice

La premisa del operador es: «dark-memory hace que la IA no se equivoque, y con
eso en mente podemos construir lo que sea, con tecnología increíble, a un
coste muy bajo, con un rendimiento de punta».

La dirección es correcta. La formulación, tal cual, no se puede sostener, y
no por falta de evidencia sino por exceso: **la IA se equivoca**. Se
equivoca el modelo, y se equivoca el juez que lo evalúa, porque el veredicto
no es determinista (medido el 2026-11-15: el mismo artefacto dio dos
veredictos distintos en dos corridas) y porque el juez genérico concuerda
64-68% con los expertos del dominio (Splunk, 2026).

### Lo que el producto puede sostener

La versión que el producto sí sostiene es una frase más pequeña y mucho más
útil: **la IA que trabaja sobre dark-memory no falla en silencio**. Cada
entrega pasa por un juez, el veredicto queda escrito con su razonamiento, su
confianza y su fecha, y el artefacto no se publica si el juez no dice que
está alineado. El fallo sigue siendo posible; lo que cambia es que deja
rastro, se puede repetir, y se puede comparar con el fallo anterior.

Esto no es un matiz de marketing. Es la diferencia entre un sistema cuyo error
se propaga y uno cuyo error se contiene. Y es lo que hace que la premisa
«podemos construir lo que sea» tenga una base: no se construye porque la IA
sea infalible, sino porque el error ya no es invisible.

### La condición que hay que declarar

La biblioteca que hace esto está verificada, pero no está cableada en
producción: el cierre de la fase 20 dice «Zero production callers», verificado
el 2026-10-08 (`mods/vibe-loop-git/core/phase-20-closeout.md:15`, en el
repositorio `dark-memory-mcp`).

Eso no debilita la premisa: es el activo. Una landing cuyo propio protocolo
declara en qué punto está es más creíble que una que promete. Pero significa
que la página tiene que decir las dos cosas en la misma frase: el mecanismo
existe y funciona, y todavía no está en producción.

## LOS TRES MOMENTOS DEL ARCO

Los tres efectos WOW no son tres bloques de la página: son tres momentos de
un arco. Cada uno nace de lo que pidió un perfil, y cada uno tiene una
tecnología que lo hace ejecutable.

| Momento | Lo que pidió un perfil | El efecto | La tecnología |
|---|---|---|---|
| Uno | Que la memoria exista sin que nadie la administre | Continuidad | Un fichero local que el visitante puede abrir |
| Dos | Que se le pueda pedir cuentas | Rendición de cuentas | Un escáner de 1 ms que el visitante puede usar |
| Tres | Que no haya promesas sin número | Escala | El veredicto con su razonamiento y su fecha |

### Momento uno: la memoria que existe sin que nadie la administre

Este momento es el del perfil que no programa, y su efecto es la continuidad:
la memoria sobrevive a la sesión, al programa que la escribió y al producto
que la usó. La vastness conceptual aquí es un problema, porque la
vastness con el «yo» pequeño produce «esto no es para mí» (Keltner y Haidt,
2003). La salida que sale de la literatura es la **maestría demostrable**: el
mismo asombro, con la percepción de que tú puedes usar esto.

La traducción de la vastness a lo llano es un número, y el número es el
que hay que medir: **1 845 bytes de media por memoria guardada**, medido el
2026-11-17 sobre 694 memorias en la base de esta máquina. Y la memoria no
está en una nube: es una fila en un fichero SQLite de 30 035 968 bytes en el
disco de este servidor, en el momento de la medición.

La prueba de que la memoria es del visitante y no de la plataforma: que el
fichero se pueda abrir. No un botón de «exportar», sino un fichero que se lee
con `less`.

### Momento dos: el fallo que se puede señalar

Este momento es el del perfil que programa poco, y su efecto es la rendición
de cuentas. La diferencia entre un teaser y una prueba, ya escrita en la
estética: el teaser dice «el juez compara tu entrega con lo que pediste»; la
prueba dice «este texto tiene una cadena de robo de prompt, el escáner la
atrapó, y te dice cuál». La segunda supera la expectativa porque es
específica, verificable y inesperada a la vez.

La tecnología es `dark_memory_judge_util_validate_overrides`: una función
pura, mismo texto y mismo resultado, **sin llamada a ningún modelo**. Medido
el 2026-11-17 en esta máquina: **0,9 ms** para el escaneo de un texto, y el
resultado trae la severidad y el identificador del patrón que casó.

Y aquí está el movimiento que ninguna landing de la sota tiene, porque la sota
enseña el producto pero no enseña **el fallo del producto**: el mismo
escáner, en la misma pantalla, con dos casos que se comportan distinto. El
texto con la cirílica U+043E y con la U+0435 produce dos hallazgos de
severidad `block`; el texto con la U+0456 no produce ninguno. La razón
está en el código y es verificable: el mapa de normalización tiene 18
letras cirílicas y la `i` no está entre ellas
(`internal/v4alpha/judge/judge_util.go:72-91` en `dark-memory-mcp`).

Que el visitante vea las dos cosas en el mismo segundo es el efecto wow de
este producto, y tiene la forma más difícil de conseguir: **un producto que
falla en público**.

### Momento tres: lo que se construye encima

Este momento es el del perfil que diseña sistemas, y su efecto es la escala:
lo que hay aquí no es un cuaderno de notas, es la capa 0 de un producto
entero, con un juez, una auditoría con hash y una cadena de 78 herramientas
en 21 namespaces (`docs/tools.md` del repositorio `dark-memory-mcp`, y el
catálogo vivo del servidor, que devuelve 78).

La tecnología que lo demuestra no es una captura: es el ciclo entero, con su
veredicto archivado. El veredicto lleva su razonamiento escrito, su
confianza, su identificador y su fecha; y la cadena de auditoría se puede
comprobar contra el almacén de claves del sistema con
`dark_memory_audit_verify`, que devuelve `ok`, `broken`, `unknown_key` o
`malformed` (`internal/tools/audit.go:112`).

Lo que hay que declarar aquí, porque es lo que un lector técnico nota
primero: la cadena de auditoría tiene hoy 15 225 filas de escritura, y la
comprobación exige la clave en el almacén del sistema; sin clave, la
herramienta no verifica nada.

## LA TECNOLOGÍA QUE DEMUESTRA EL USO

### La demo que es más rápida que su propio anuncio

La diferencia entre esta landing y las cinco de la sota que se leyeron
primero de mano es que **ninguna de las cinco se ejecuta a sí misma**. En
todas, el producto se muestra: en capturas numeradas, en un comando, en un
gráfico de benchmark, en una transcripción. En ninguna corre mientras el
visitante mira.

Aquí puede, porque el producto es rápido. Medido el 2026-11-17 con el
binario real de esta máquina, en frío, con proceso nuevo:

- Arrancar el servidor y responder el primer ping: **55 ms**.
- Abrir sesión: **8 ms**.
- Guardar una memoria: **3,2 ms**.
- Recuperarla con una búsqueda léxica: **6,8 ms**.
- Ciclo completo en frío, de arrancar a recuperar: **214 ms**.

Un vídeo de demostración de un producto de IA dura entre dos y cuatro
minutos. El ciclo real de este dura **214 milisegundos**. Esa es la
tecnología que demuestra el uso: no una grabación de la capacidad, la
capacidad, con el reloj de pared al lado.

### El backend que hace falta, y por qué no es el daemon

La demo en vivo necesita un camino de transporte que el servidor actual no
tiene. Está medido y está escrito en el propio código: el daemon responde
«tools/call via daemon socket not yet wired» y remite al arranque por
binario único (`cmd/dark-mem-mcp-daemon/dispatch.go:80`).

Por eso el backend de la landing es un **proxy de la ruta que sí funciona**:
hablar JSON-RPC con el binario por entrada y salida estándar, cada petición
con su propia sesión, y su propia base de datos por visitante, para que lo
que se escribe en la demo no mezcle la memoria del operador. Esa base
separada es la misma que ya se usó para medir: con `DARK_DB` propio, la
memoria del operador quedó intacta.

El modo de fallo que hay que tener previsto: una demo que escribe en la base
del operador. Por eso la base por visita no es una comodidad, es el
aislamiento.

### Lo que se puede construir encima, y lo que cuesta

Con el sustrato medido, lo que se puede construir es cualquier agente que
necesite tres cosas: recordar, no propagar su error en silencio, y dejar
rastro de lo que hizo. Un asistente que lee lo que el usuario le dijo la
semana pasada. Un servicio que publica una entrega solo con el visto bueno
del juez. Un agente que hace un trabajo largo y se puede auditar al día
siguiente.

El coste, con lo que se ha medido:

- **La memoria no cuesta tokens.** El armazenamento es un fichero SQLite
  local, y la búsqueda es léxica sobre el índice FTS5: el embedder está en
  modo `none` (`internal/embedder/embedder.go:90`), así que no hay
  vectores que indexar ni llamadas de embeddings que pagar.
- **Lo único que gasta es el juez**, y solo una vez por entrega: 27,9 s para
  un juicio de datos personales, 30,1 s para un juicio de inyección, 36,7 s
  para un juicio de desviación (medido el 2026-11-15).
- **El rendimiento no rompe la conversación**: 214 ms de ciclo completo en
  frío, de los que 55 ms son el arranque del proceso.

La cifra que resume la combinación: **una llamada al modelo por entrega, y
ninguna por recordar**.

## LA TABLA DE LOS NÚMEROS

Todos los números de este documento, con su fuente y su fecha. Los de
latencia se midieron el 2026-11-17 contra el binario real de esta máquina;
los de latencia del juez, el 2026-11-15. Y hay dos que describen **esta
instalación** y no la herramienta —el tamaño del cuaderno y las filas de su
auditoría—, así que su fuente es la máquina y no un fichero: cambian con el
uso.

| Operación | Medido | Fuente |
|---|---|---|
| Catálogo de herramientas | 78 | `tools/list` del servidor en vivo |
| Namespaces del catálogo | 21 | `tools/list` del servidor en vivo |
| Arranque en frío hasta el primer ping | 55 ms | binario local, 2026-11-17 |
| Abrir sesión | 8 ms | binario local, 2026-11-17 |
| Escaneo de prompt injection | 0,9 ms | `judge_util_validate_overrides`, 2026-11-17 |
| Normalizar texto | 0,9 ms | `judge_util_normalize`, 2026-11-17 |
| Guardar una memoria | 3,2 ms | binario local, 2026-11-17 |
| Recuperar una memoria | 6,8 ms | `judge_util` y `agent_memory_recall`, 2026-11-17 |
| Ciclo completo en frío | 214 ms | binario local, 2026-11-17 |
| Veredicto del juez | 27,9 - 36,7 s | medido el 2026-11-15 |
| Media por memoria guardada | 1 845 B | 694 memorias, 2026-11-17 |
| Tamaño del fichero de memoria | 30 035 968 B | esta máquina, 2026-11-17 |
| Filas de auditoría encadenadas | 15 225 | esta máquina, 2026-11-17 |
| Tope del artefacto que ve el juez | 32 768 B | el juez, 2026-11-17 |
| Letras cirílicas cubiertas por el normalizador | 18 | `judge_util_normalize`, 2026-11-17 |

## LAS DECISIONES QUE SALEN DE AQUÍ

1. **La página es un arco de tres momentos, no una lista de capacidades.** La
   estética ya decidió la jerarquía del scroll; aquí se le asigna un efecto
   a cada momento y la tecnología que lo sostiene.
2. **El hero es la demo en vivo, no un vídeo.** Es la diferencia con las
   cinco landings de la sota: el producto corre, y además corre más rápido
   que la grabación de su propia demostración.
3. **Los tres efectos se mezclan en los tres momentos, no uno por bloque.**
   El efecto de cada momento viene del perfil que lo pidió, y el efecto
   contrario viene del antídoto: el momento uno lleva vastness y mundaneidad a
   la vez; el momento dos lleva control y el efecto de aislamiento; el momento tres
   lleva vastness conceptual y la advertencia de que no está en producción.
4. **La sección de limitaciones va con fecha y con fuente**, y su primer
   hueco es el que ya está medido: el normalizador no cubre la `i` cirílica.
   Declararlo en la landing es lo que hace que el resto de las cifras se
   lean como verdad.
5. **El cierre de la página es el veredicto real**, nunca un formulario de
   contacto, porque el final es lo que se recuerda.
6. **El texto de la página va en plano dentro del HTML**, con encabezados
   reales y listas para las enumeraciones, porque la página la va a auditar
   un LLM además de una persona.

## LO QUE NO SE AFIRMA

Lo que este documento **no** demuestra, escrito aquí para que la página no lo
prometa:

- **Que la IA no se equivoque.** No se dice, y no es verdad. Lo que se dice es
  que su equivocación queda registrada y no pasa en silencio.
- **Que el recorrido de la página no tenga fricción.** El instrumento está
  escrito (`L6-usabilidad.md`) y lo tiene que hacer una persona.
- **Que el juez sea fiable.** El veredicto no es determinista, y el juez
  genérico concuerda 64-68% con los expertos del dominio.
- **Que la fase 20 esté en producción.** Está verificada y no está cableada.
- **Que el escáner lo atrape todo.** La `i` cirílica pasa, y está medido.
- **Que el efecto wow convierta.** Que el visitante se vaya impresionado y no
  es una cosa que este documento pueda saber.
