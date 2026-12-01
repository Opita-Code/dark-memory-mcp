# La opinión, para quien diseña sistemas

> La tercera de las tres opiniones por perfil. Una opinion por documento,
> porque el juez evalua un artefacto contra un intent: mezclarlas daria un
> veredicto sobre una mezcla.
>
> [Quien no programa](L-LANDING-perfil-nocoder.md) ·
> [El low-coder](L-LANDING-perfil-lowcoder.md) ·
> [El indice](INDICE.md)

## QUE ES ESTE DOCUMENTO

Una hipotesis, no una medicion.

El arquitecto es el perfil que ya sabe lo que hace la memoria persistente, y
por eso no le sorprende. Lo que le sorprende es **una cosa concreta**: que
el sistema declare, por escrito y con fecha, lo que todavia no hace, y que
un test rompa el build si esa declaracion deja de ser cierta.

## DONDE ESTA LA PSICOMETRIA DE ESTE PERFIL

En la **desconfianza calibrada**, que es un concepto distinto del *small self*.

Este perfil es el que mas desconfia y el que mas sabe calibrar. Su pregunta
no es «¿me puede sorprender?» sino «¿se puede auditar?». Y tiene una
herramienta para eso, que es el hecho de que el artefacto se pueda medir.

El otro efecto que le toca es el de **arbitraje**: la revision de la
literatura de LLM-como-juez (Zheng et al., 2023) encuentra un sesgo de
autosatisfaccion del 10% en GPT-4 y del 25% en Claude-v1. Un juez que
evalua el trabajo de un LLM, con un LLM como autor, tiene ese sesgo
**declarado**. Y por eso mismo, un juez que publica su sesgo y su
confianza es mas creible para este perfil que un juez que no dice nada.

## COMO LE SORPRENDERIA

**Lo que no esperaria: el inventario de lo que NO esta medido.**

Este perfil esta acostumbrado a que los productos digan «enterprise-grade»,
«audit-ready», «SOC2». Y espera, razonablemente, que sean palabras. La
sorpresa es encontrar lo contrario: un repositorio que dice, con fecha, que
la fase 20 se cerro con **cero llamadores en produccion**, que hay 78
herramientas canonicas y 3 extras que solo existen si se arma una variable
de entorno, que Postgres devuelve `notImpl` en 58 metodos, y que el
veredicto de un juez es de **un solo juez**, con su intervalo de confianza y
su aviso de que una autoridad que juzga es correlacionada, no revision
independiente.

Eso es la forma exacta de la sorpresa para este perfil. No es la capacidad:
es la **disciplina de no vender de mas**.

Y la segunda sorpresa, tecnica: **la cadena de auditoria con hash**. No un
log: una cadena HMAC que se puede verificar contra el keyring, con una
herramienta que dice `ok`, `broken` o `unknown_key`. Para quien ha peleado
con la trazabilidad en un sistema distribuido, que un cuaderno de notas
tenga eso, y que ademas se pueda auditar desde la landing, es un argumento
mas fuerte que cualquier numero de herramientas.

La tercera, y es la que mas le gusta a este perfil: **que el protocolo
este escrito, incluidos sus fallos**. El `phase-20-closeout.md` documenta
los diez defectos que se encontraron construyendo la capa de honestidad, y
dice que los dos peores fueron invisibles a la suite de tests que los
entrego. Y la leccion que guardaron — «para artefactos que van a ser
auditados por humanos, renderiza y lee la salida» — es una leccion de
oficio, no de marketing.

## QUE HAY QUE TENER CUIDADO

**El riesgo aqui es el contrario del de los otros dos perfiles: que la
honestidad parezca incompetencia.**

Un archivo que dice «esto no esta cableado» y «esto no esta medido» es,
para la audiencia general, una lista de excusas. Para el arquitecto es una
especificacion. Y la landing no puede ser las dos cosas a la vez.

La salida es la **misma cifra con dos lecturas**: el numero de primitivas
cableadas (2 de 9) es un dato de cobertura, y el numero de tests (351) es un
dato de garantia. Publicar los dos al lado, con su fecha y su alcance, es lo
que hace que la honestidad se lea como rigor y no como deficit.

Segunda trampa, y es seria: **el juez tiene sesgo y lo puede tener en contra
del visitante**. Si un arquitecto pega su codigo en el verificador publico
y el juez le dice `drift_detected` porque el modelo tuvo un mal dia, la
landing le ha hecho dano. Y no es hipotetico: el veredicto **no es
determinista** (MiniMax ignora el `temperature`; el mismo artefacto dio
`drift_detected` 0.99 y `aligned` 0.91 en corridas distintas, MEDIDO el
2026-11-15).

Por eso el juez en vivo **no puede ser la demo principal**. Un veredicto
archivado, con su razonamiento y su fecha, es evidencia. Un veredicto en
vivo, de un solo juez no determinista, es una apuesta.

Tercera: **la vastness, aqui, si funciona**. Este perfil es el unico de los
tres que no sufre el small self con un sistema grande: la complejidad es lo
que espera. Asi que el hero puede ser tecnico de verdad: el protocolo de 13
loops, el mapa de namespaces, la tabla de edge cases del juez. Con este
perfil, la prueba de que la pagina es para gente seria es **enseñarle el
mapa de las 15 edge cases**.

## QUE TENDRIA QUE VER PARA QUE ESTO SEA VERDAD

1. **El mapa de edge cases**: los quince, con lo que caza cada uno y con su
   severidad. Es el bloque que solo le importa a este perfil, y el que mas
   demostraría rigor.
2. **Un veredicto archivado con su razonamiento**, su confianza y su
   identificador. Con la advertencia de que es un solo juez.
3. **La cadena de auditoria verificable**, y la herramienta que la
   comprueba.
4. **El limite de 32 KiB y el de 4096**, declarados. Este perfil es el
   unico que los va a mirar, y mira bien.

## LO QUE NO SE AFIRMA

Que a este perfil le importe. Que la honestidad converja mas. Que el juez
sea fiable: **no lo es**, y el repo lo dice (el juez generico concuerda
64-68% con los expertos del dominio, Splunk 2026; el veredicto no es
determinista, MEDIDO el 2026-11-15).

Tampoco se afirma que la disciplina de declarar lo que no esta medido
provoque confianza. Esa es una hipotesis, y la unica forma de cerrarla es
que alguien de este perfil mire la pagina y diga si le sirve o no.

## FUENTES

- *Phase 20 Closeout — the honesty work*:
  `mods/vibe-loop-git/core/phase-20-closeout.md` (los diez defectos, la
  leccion de renderizar y leer, el zero production callers).
- El estado medido: `docs/v4-status.md` del repo `dark-memory-mcp` (la
  regla de que un test falla el build si el documento se contradice con el
  codigo).
- Zheng, L. et al. (2023) — el sesgo de autosatisfaccion del juez.
- Splunk (2026) — el limite del 64-68% entre juez generico y experto.
- MEDIDO el 2026-11-15 en esta maquina — el veredicto no determinista.
