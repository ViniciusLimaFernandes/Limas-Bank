# Banco Lima’s

Leilão de Natal pela rede local. Um leiloeiro acompanha as ofertas no iPad e cada participante joga pelo celular. Um único processo Go serve a interface, recebe os lances e grava tudo no SQLite. Fontes, ilustrações e scripts fazem parte do binário.

## Primeiro ensaio no Raspberry Pi

Use Linux ARM64 com Docker e Compose v2. A aplicação funciona sem internet depois de instalar a imagem. No primeiro acesso, o usuário é **leiloeiro**. Guarde a senha mostrada no terminal.

### Com a imagem do pull request

Em GitHub Actions, abra a execução bem-sucedida do PR e baixe o artefato **limas-arm64**. Extraia o ZIP e copie o arquivo limas-arm64.tar para o Raspberry. Na pasta que contém compose.yaml, execute os comandos abaixo, ajustando o caminho do arquivo se necessário.

```sh
docker load -i ~/limas-arm64.tar
umask 077
test -f .env || printf 'ADMIN_PASSWORD=%s\nIMAGE=banco-limas:ensaio\n' "$(openssl rand -hex 16)" > .env
grep '^ADMIN_PASSWORD=' .env
PLAYERS=3 PORT=8081 docker compose -p limas-ensaio up -d
```

Se já existir um arquivo .env, confira nele a senha e o nome da imagem. A senha de inicialização precisa ter 10 a 72 bytes. Ela só cria a conta do leiloeiro em um banco novo. Editar o arquivo depois não troca uma senha gravada.

Abra http://pi-server.local:8081 ou use o IP do Raspberry na rede. Cadastre três pessoas em **Participantes**, entregue o acesso e a senha de cada uma em particular e peça que toquem em **Entrar no salão**. Teste o mesmo lance em dois celulares. Confira o resultado, reinicie o contêiner e confira o saldo de novo. Quando terminar, pare o ensaio com `docker compose -p limas-ensaio down`. O volume fica preservado.

### Com o código-fonte

Para testar sem esperar o registro de imagens, execute no diretório do repositório. O build precisa de internet. É possível fazê-lo em outro computador para poupar memória no Pi.

```sh
docker buildx build --platform linux/arm64 -t banco-limas:ensaio --output type=docker,dest=limas-arm64.tar .
```

Transfira o arquivo e siga o ensaio acima. Para testar diretamente na arquitetura da máquina de desenvolvimento, use `docker build -t banco-limas:ensaio .` e pule o docker load. Para rodar sem Docker, use Go compatível com go.mod.

```sh
export ADMIN_PASSWORD="$(openssl rand -hex 16)"
echo "$ADMIN_PASSWORD"
PLAYERS=3 DATA_DIR=./data/ensaio go run .
```

Sem Docker, a porta é 8080. Nunca compartilhe uma pasta de dados entre processos simultâneos.

## Festa com 12 participantes

Mantenha o mesmo .env e use **outro nome de projeto** para começar com um volume vazio. O leiloeiro tem uma conta separada. Para também jogar, ele precisa de uma das 12 contas de participante em outro navegador ou aparelho.

```sh
PLAYERS=12 PORT=8080 docker compose -p limas-festa up -d
docker compose -p limas-festa ps
```

Abra http://pi-server.local:8080 ou o IP do Raspberry. Use a mesma rede Wi-Fi e confira se ela permite comunicação entre clientes. Mostre o endereço da aba Participantes ao grupo. Se abrir pelo próprio servidor, substitua localhost pelo IP da rede. Cada pessoa pode usar o site diretamente. O manifesto permite adicionar um atalho à tela inicial nos aparelhos compatíveis.

- O nome e o acesso podem ser corrigidos até abrir a primeira rodada. Redefinir a senha encerra as sessões antigas da pessoa. A lista de cadastrados fica congelada depois da abertura, inclusive se a rodada for cancelada.
- Presença e cadastro são distintos. Perder o Wi-Fi não tira ninguém da disputa. Em caso de reconexão, aguarde o estado atualizado antes de ofertar. Lances offline não ficam em fila.
- Todos têm 100 Limas para o evento inteiro. Não há recarga, empréstimo, transferência ou débito manual. Cada pessoa pode ganhar um premium e um normal.
- **Premium** começa em 10 e sobe de 10 em 10. **Normal** começa em 5 e sobe de 5 em 5. O botão sempre mostra o total da oferta. Quem está à frente aguarda outro lance.
- Vence a maior oferta aceita. Em toques simultâneos, vale a primeira entrada na fila do servidor. O horário do celular não interfere. Uma oferta desatualizada exige outro toque. A classificação mostra a melhor oferta de cada pessoa e o horário de São Paulo.
- O leiloeiro encerra e confirma o resultado. Se a liderança mudar, a confirmação anterior perde a validade. Só o vencedor paga. Uma rodada vazia pode ser cancelada e reapresentada.
- **Faça os premium primeiro.** Quando só faltar um cadastrado sem premium, o leiloeiro confirma a entrega direta por 90 Limas, mesmo se a pessoa estiver desconectada. Com menos de 90 a entrega fica bloqueada. O último normal exige lance de 5 ou mais.
- É possível gastar todo o saldo. O aviso permite desistir antes do lance. Sem saldo suficiente, um presente pode ficar sem comprador. O sistema não altera a regra para forçar a entrega.

## Imagem pública e atualizações

O fluxo de CI testa o código e o Compose. Push em master publica `ghcr.io/viniciuslimafernandes/limas-bank:latest` e uma tag por commit para linux/arm64 e linux/amd64. Tags iniciadas por v também geram imagens versionadas. Depois da primeira publicação, o proprietário deve conferir a visibilidade do pacote no GHCR e escolher **Public** se quiser download anônimo. O repositório público e o pacote têm permissões próprias.

Para usar a imagem do registro, remova a linha IMAGE do .env ou substitua por uma tag publicada. Baixe e atualize antes da festa, preservando o nome do projeto e o volume.

```sh
docker compose -p limas-festa pull
docker compose -p limas-festa up -d
```

## Operação e dados

- O banco fica em /data/limas.db no volume **dados** do projeto, junto com os arquivos auxiliares do SQLite. O tamanho da partida fica salvo no banco. Para outro evento, use outro projeto. Evite `down -v` em volumes da festa.
- A aplicação usa HTTP local. Mantenha a porta na rede doméstica. Use senhas exclusivas do jogo, pois o tráfego HTTP não é criptografado. Para HTTPS, termine TLS em um proxy local com certificado confiável, mantenha o Host original, desative buffering em /api/events e defina SECURE_COOKIE=1 no ambiente do serviço.
- O arquivo .env, o banco e os backups devem permanecer privados. O banco contém contas, hashes de senha, sessões, lances e vendas. Não coloque segredos no build.
- Para backup, pare a aplicação e copie a pasta inteira. Guarde o backup com acesso restrito.

```sh
umask 077
mkdir -p ./data/backup
docker compose -p limas-festa stop banco
docker compose -p limas-festa cp banco:/data/. ./data/backup
docker compose -p limas-festa start banco
```

Para restaurar em um volume novo, use o mesmo PLAYERS e a mesma versão da imagem. Monte o backup em modo de leitura em um contêiner auxiliar e ajuste o proprietário para 10001. O exemplo pressupõe 12 participantes e um projeto limas-restaurado ainda sem dados.

```sh
docker compose -p limas-restaurado create banco
docker run --rm -v limas-restaurado_dados:/dest -v "$PWD/data/backup:/src:ro" alpine:3 sh -ec 'test ! -e /dest/limas.db && cp -a /src/. /dest/ && chown -R 10001:10001 /dest'
docker compose -p limas-restaurado start banco
```

## Desenvolvimento

O servidor usa POST /api/command para comandos, GET /api/state para leitura e GET /api/events para eventos SSE. A fila serializa lances e fechamentos. A versão da rodada e a chave do comando evitam vendas duplicadas. O saldo deriva das vendas confirmadas em transações do SQLite.

```sh
go vet ./...
go test -race ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o limas .
```

Os testes cobrem 24 vendas, ofertas concorrentes, permissões, repetição de comandos, encerramento simultâneo, reinício, falha de gravação e a entrega de 90. As fontes locais DM Sans e Fraunces estão sob a SIL Open Font License nos arquivos web/OFL-*.txt.
