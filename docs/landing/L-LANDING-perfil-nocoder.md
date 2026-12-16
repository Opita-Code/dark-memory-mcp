# La opinión, para quien no programa

> La primera de las tres opiniones por perfil. Una opinion por documento,
> porque el juez evalua un artefacto contra un intent: mezclarlas daria un
> veredicto sobre una mezcla.
>
> [El low-coder](L-LANDING-perfil-lowcoder.md) ·
> [El arquitecto](L-LANDING-perfil-arquitecto.md) ·
> [El indice](INDICE.md)

## QUE ES ESTE DOCUMENTO

Una hipotesis, no una medicion. Alguien que no programa no usa el servidor
MCP: usa el producto que esta encima, y dark-memory es el sustrato invisible
que lo sostiene. Que es exactamente el sentido de la vision del repo: «y no
hace falta saber programar para tenerla».

Por eso la sorpresa que se le atribuye a dark-memory no es tecnica. Es que
**su memoria sigue ahi**.

## DONDE ESTA LA PSICOMETRIA DE ESTE PERFIL

En la distancia entre lo que la persona espera y lo que encuentra.

La expectativa previa de quien no programa ante un producto de IA es que
todo esto es un problema de confianza: «este sitio me va a pedir la tarjeta,
mis datos se van a perder, y un dia va a fallar y no habra quien me lo
explique». La literatura de la usabilidad de herramientas sin codigo es
consistente en esto: lo que frena la adopcion no es la falta de capacidad,
es la falta de **control percibido**.

Y hay una instruccion del propio repo que encaja exactamente: «lo que se lee
sin cuenta llega al cien por ciento; lo que pide cuenta se pierde casi
entero».

## COMO LE SORPRENDERIA

**Lo que no esperaria: que la memoria exista sin que nadie la administre.**

La sorpresa llega en el momento en que la persona vuelve a su herramienta de
todos los dias y encuentra que **se acuerda**. No que «tiene una memoria»:
que la cosa que ya usaba responde a lo que dijo hace tres semanas, sin
que nadie le haya pedido que la guardara, sin que haya tenido que
configurar nada, sin cuenta.

Y la segunda sorpresa, mas pequena y mas duradera: **que no pueda perderla**.
La memoria esta en su disco, en su maquina. No es una suscripcion que se
cancela. No es una nube ajena. Si el producto desaparece, la memoria sigue
en el archivo. Eso, para quien nunca ha decidido nada sobre sus datos, es
una tranquilidad que no cabe en una promesa de marketing: se demuestra
mirando el archivo.

La tercera, y es la que decide la pagina: **que el mismo agente que trabaja
con ella se juzgue a si mismo**. Que no haya que confiar en la palabra del
producto, sino que exista un veredicto con su razon y su fecha, hecho por
otro, guardable. Para alguien que nunca ha podido verificar nada, que le
digas «aqui esta el registro, con la firma» vale mas que veinte adjetivos.

## QUE HAY QUE TENER CUIDADO

**El efecto wow no es el mismo efecto para este perfil.** El awe de Keltner y
Haidt, con su vastness y su necesidad de alojamiento, en este perfil puede
volverse en la EXACTA cosa que produce el efecto contrario: la sensacion de
«esto no es para mi». Un sistema de 78 herramientas, 21 namespaces, hash
HMAC, MSS y RLS es exactamente lo que produce el small self.

La leccion operativa es al reves de la del arquitecto: **aqui la vastness
hay que esconderla detras de la mundaneidad**. En vez de «78 herramientas
canónicas en 21 namespaces», la frase que funciona es «se acuerda de lo que
le dijiste la semana pasada». Y la prueba, en vez de un diagrama de
arquitectura, es una **nota escrita por el visitante que el servidor guarda
y devuelve**.

Y hay un riesgo mas grave, que es de honestidad: si la landing le dice a
este perfil que hay 78 herramientas, la persona no lo va a traducir. Lo
va a leer como «esto es complicado» y se va. La regla del repo lo dice:
«un numero tecnico no dice nada sin traducirlo». Y aqui la traduccion no es
«78 herramientas»: es «no tienes que hacer nada para que funcione».

## QUE TENDRIA QUE VER PARA QUE ESTO SEA VERDAD

Tres cosas, y si la landing no las enseña, la hipotesis es humo:

1. Que el visitante escriba algo y lo **vea volver**, con su identificador.
2. Que vea **donde vive** esa memoria, en un archivo, con un tamaño.
3. Que vea el **veredicto** de una entrega, con su razonamiento escrito.

Ninguna de las tres necesita saber programar. Las tres son la traduccion
de la vastness a lenguaje llano.

## LO QUE NO SE AFIRMA

Que un no-coder vaya a usarlo. Que la sorpresa vaya aKHRConvertirse en
uso. Que el recorrido sin friccion este medido: **no lo esta**. El
instrumento esta escrito (las cinco psicometrias de
[L6-usabilidad](L6-usabilidad.md)), pero un recorrido lo tiene que hacer una
persona, y nadie lo ha hecho.

Esto es lo que el.repo declara cuando cierra un loop sin la medida: se
declara como no cumplido, no como cumplible.

## FUENTES

- La audiencia y su regla, en `vibe-tools/estado.json` (`audiencia.perfil` y
  `audiencia.regla`).
- La vision del repo: `vibe-tools/estado.json` (`vision.texto`).
- El instrumento de usabilidad y por que no lo puede cerrar un agente:
  [L6-usabilidad](L6-usabilidad.md).
- Keltner, D. y Haidt, J. (2003). *Approaching awe.* El small self.
- Bandura, A. — autoeficacia y aprendizaje vicario.
- Reber, R., Schwarz, N. y Winkielman, P. (2004). *Processing fluency.*
  La fluencia sube la credibilidad.
