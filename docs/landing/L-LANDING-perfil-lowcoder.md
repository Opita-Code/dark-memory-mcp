# La opinión, para quien programa poco

> La segunda de las tres opiniones por perfil. Una opinion por documento,
> porque el juez evalua un artefacto contra un intent: mezclarlas daria un
> veredicto sobre una mezcla.
>
> [Quien no programa](L-LANDING-perfil-nocoder.md) ·
> [El arquitecto](L-LANDING-perfil-arquitecto.md) ·
> [El indice](INDICE.md)

## QUE ES ESTE DOCUMENTO

Una hipotesis, no una medicion.

El low-coder es el perfil mas denso, y por eso hay que empezar por una
distincion. Hay al menos tres personas distintas ahi dentro:

- **quien usa herramientas y las combina** (n8n, Zapier, hojas de calculo
  con formulas, un poco de Python copiado de Stack Overflow).
- **quien construye con un agente** y no lee lo que genera, pero lo
  despliega.
- **quien publica lo que construye** y quiere que otros lo usen.

Los tres tocan dark-memory, pero por puertas distintas. Y el repo ya tiene
las tres: el cuaderno del agente (la memoria), el vibe-loop (la promesa y
el juez), y el marketplace (publicar y que lo usen otros).

## DONDE ESTA LA PSICOMETRIA DE ESTE PERFIL

En el control.

La literatura de low-code y no-code tiene un hallazgo consistente y
relevante: lo que se desarrolla en estos entornos no es solo la
**habilidad tecnica**, sino la **metacognicion**. Matook (2024) lo
documenta en el contexto exacto: la motivacion, la autonomia y el enfoque
estrategico en el desarrollo de aplicaciones son los que construyen las
capacidades metacognitivas, y el desarrollo en si mismo es un caso
particular de metacognicion aplicada.

Y hay un hallazgo adyacente, de la revision de vibe coding frente a agentic
coding (Sapkota et al., 2025): el **locus de la agencia**. En vibe coding
la persona es «director, copiloto y escritor de prompts»: esta presente en
cada micro-tarea. En agentic coding, la persona es «arquitecto, gestor de
proyecto y supervisor»: define el objetivo, vigila, y verifica al final.

El low-coder esta exactamente en la frontera, y va saltando de un lado al
otro. Ese salto es la fuente de su frustracion y de su satisfaccion.

## COMO LE SORPRENDERIA

**Lo que no esperaria: que el agente se acuerde de lo que el le dijo, y que
pueda pedirle cuentas.**

El low-coder ya sabe usar una IA. Lo que no ha tenido nunca es un agente
que **recuerde y que se pueda auditar**. La sorpresa seria concretamente
esta: el agente vuelve con el contexto de la semana pasada, y ademas el
trabajo que hizo aparece con un veredicto al lado.

Y la sorpresa anadida, que es la del marketplace: **que lo que construye
pueda publicarse, con su licencia, y que un juez lo evalue antes de que
salga**. Para quien ha publicado un script en un foro y no ha vuelto a
mirarlo, que su trabajo pase por un juez con rúbrica antes de publicarse es
algo que no habia visto.

Tercera sorpresa, y es la que mas pesa para este perfil: **el marketplace
es el mecanismo de transferencia**. La memoria «de la persona» del repo
incluye lo que la persona **aprendido** y sus herramientas. Lo que has
publicado es parte de tu memoria, y lo que otros publican es memoria
ajena que se puede instalar. Eso convierte al low-coder en el perfil donde
la red de memoria tiene mas sentido.

## QUE HAY QUE TENER CUIDADO

**La mayor trampa de este perfil es el falso verdict.** En vibe coding, el
codigo generado se ejecuta **fuera** del modelo: el LLM no tiene un modelo
del runtime en la mayoria de los casos. El agente produce algo que el
desarrollador tiene que ejecutar y probar. Con dark-memory, el agente
**ejecuta y verifica**: hay un juez, y hay una cadena de auditoria.

El riesgo es que el low-coder crea esa expectativa y no la note. Si la
landing dice «el agente verifica tu trabajo» y lo que quiere decir es
«un LLM leyo tu codigo y opinó», eso es exactamente el fallo que el propio
juez puede tener (un juez generico concuerda 64-68% con los expertos del
dominio, Splunk 2026). **Hay que decir que es un juez, con su confianza y
su limite, no que sea verdad.**

Segunda trampa: el presupuesto de atencion. Este perfil va a usar la
landing como el usa el repo: por capas. La imagen, el estado, el registro
en lenguaje llano, el archivo. **La landing tiene que funcionar como
capa 1 y capa 2**, y el resto es direccion, no lectura.

## QUE TENDRIA QUE VER PARA QUE ESTO SEA VERDAD

1. **Un comando copiable** que funcione sin cuenta. Es lo que hace la sota
   (Cloudflare: un comando por bloque) y es lo que este perfil puede pegar
   sin decidir nada.
2. **El ciclo completo a la vista**: promesa, trabajo, veredicto, con el
   mismo formato de las seis fases del protocolo.
3. **El veredicto con su confianza y su ponderacion.** No un ok pelado.
   Este perfil es el unico de los tres que sabe leer esa cifra sin
   desalarse, y por eso no hay que abreviarlo.

## LO QUE NO SE AFIRMA

Que este perfil vaya a publicar. Que el marketplace lo use. Que el
recorrido de publicacion no tenga friccion: **no esta medido**, y el
instrumento esta escrito en [L6-usabilidad](L6-usabilidad.md).

Tampoco se afirma que la metacognicion se transmita por usar dark-memory.
Matook (2024) mide que se desarrolla en el proceso de construir; que un
cuaderno externo la mejore es una hipotesis nuestra.

## FUENTES

- Matook, S. (2024). *Metacognitive skills in low-code app development.*
  Journal of Computer Assisted Learning. SAGE.
- Sapkota, R., Roumeliotis, K. I. y Karkee, M. (2025). *Vibe Coding vs.
  Agentic Coding.* arXiv:2505.19443. El locus de la agencia y los roles.
- *LLM-as-a-Judge* — Splunk, 2026. El juez generico y el limite del 64-68%.
- Keltner, D. y Haidt, J. (2003). *Approaching awe.*
- La audiencia por capas, en `vibe-tools/estado.json` (`audiencia.capas`).
- El instrumento de usabilidad: [L6-usabilidad](L6-usabilidad.md).
