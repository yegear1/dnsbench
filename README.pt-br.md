# dnsbench

CLI de benchmark e telemetria contínua de DNS em Go para medir latência, estabilidade e roteamento GeoDNS ao longo de horas ou dias.

**[English](README.md)** | **[Português (Brasil)](README.pt-br.md)**

[![Go](https://img.shields.io/badge/Go-1.27-00ADD8.svg)](https://go.dev/)
[![Storage](https://img.shields.io/badge/Storage-SQLite%20WAL-003B57.svg)](https://www.sqlite.org/wal.html)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

---

## Visão Geral

O `dnsbench` executa sondagens contínuas e leves diretamente contra os IPs dos resolvedores DNS (ignorando o cache do sistema operacional e do roteador) e persiste a série temporal em SQLite (modo `WAL`) para comparar o desempenho entre horários de pico e madrugada.

- **Consumo alvo:** `< 35 MB` de RAM RSS e `< 0,5%` de CPU em coleta 24/7.
- **Sondagem direta:** UDP/53, TCP/53, DoT (TLS/853) e DoH (HTTPS/443), separando *handshake* TLS frio de conexões reutilizadas.
- **Mitigação de viés:** ordem aleatória dos resolvedores por ciclo com disparo escalonado (`~200 ms` de intervalo) para evitar congestionamento na tabela NAT local.
- **Métricas coletadas:** `p50`, `p95`, `p99`, *jitter*, taxa de erro (`TIMEOUT`, `SERVFAIL`, `REFUSED`), consultas *cached* vs. *uncached* e RTT GeoDNS até os IPs de CDN retornados.

## Arquitetura

```mermaid
flowchart LR
    Config["Configuração (.env / YAML)"] -->|"Agenda"| Probe["Motor de Sondagem (UDP / DoT / DoH)"]
    Probe -->|"Consulta Direta"| Resolvers["Resolvedores DNS"]
    Probe -->|"Escrita em Lote"| Store["SQLite (Modo WAL)"]
    Store -->|"Leitura Concorrente"| Report["Relatório CLI e Exportação"]
```

## Início Rápido

Pré-requisitos: Go `1.27+`.

```bash
git clone https://github.com/ye-sandbox/dnsbench.git
cd dnsbench
cp .env.example .env
go test ./...
go build -o bin/dnsbench ./cmd/dnsbench
./bin/dnsbench --version
```

## Configuração

| Variável | Descrição | Padrão | Obrigatório |
| :--- | :--- | :--- | :--- |
| `DNSBENCH_DB_PATH` | Caminho do arquivo SQLite (modo `WAL`) | `./data/dnsbench.db` | Não |
| `DNSBENCH_INTERVAL` | Intervalo entre ciclos de sondagem (duração Go) | `2m` | Não |
| `DNSBENCH_TIMEOUT` | Timeout por consulta DNS (duração Go) | `2s` | Não |
| `DNSBENCH_RETENTION_DAYS` | Dias de retenção das amostras brutas no SQLite | `14` | Não |
| `DNSBENCH_HTTP_ADDR` | Endereço HTTP local para `dnsbench serve` | `127.0.0.1:8080` | Não |
| `DNSBENCH_ISP_RESOLVER` | IP ou `host:port` do resolvedor do ISP (sobrescreve a descoberta automática) | *(descoberta automática)* | Não |
| `DNSBENCH_RESOLVERS` | Lista separada por vírgula de resolvedores customizados (`[nome=]ip[:porta]` ou `[nome=]https://...`) | — | Não |
| `DNSBENCH_RESOLVERS_FILE` | Caminho para arquivo JSON com resolvedores customizados (substitui os padrões) | — | Não |

## Uso

```bash
# Exibe versão e uso básico da CLI
./bin/dnsbench --version

# Executa o daemon contínuo de sondagem DNS e GeoDNS (ou --once para um ciclo)
./bin/dnsbench run --db ./data/dnsbench.db --interval 2m
./bin/dnsbench run --db ./data/dnsbench.db --once --isp-resolver 192.168.1.1
./bin/dnsbench run --db ./data/dnsbench.db --once --resolver corp=10.0.0.53 --resolver mydoh=https://dns.example.com/dns-query
./bin/dnsbench run --db ./data/dnsbench.db --once --resolvers-file ./resolvers.json

# Agrega amostras do SQLite (formato table ou json)
./bin/dnsbench report --db ./data/dnsbench.db --since 24h --format table
./bin/dnsbench report --db ./data/dnsbench.db --resolver cloudflare --format json

# Exporta amostras brutas ou GeoDNS (formato csv ou json)
./bin/dnsbench export --db ./data/dnsbench.db --format csv --since 24h --out samples.csv
./bin/dnsbench export --db ./data/dnsbench.db --kind geodns --format json --since 24h

# Inicia o dashboard HTTP local e a API JSON
./bin/dnsbench serve --db ./data/dnsbench.db --addr 127.0.0.1:8080
```

## Desenvolvimento

```text
├── cmd/dnsbench/    # Ponto de entrada da CLI e testes smoke
├── docs/adr/        # Registros de Decisão Arquitetural (decisions.md)
├── .agent/          # Roadmap de tarefas (TASK.md) e contratos ativos (NOTES.md)
├── .env.example     # Modelo de variáveis de ambiente
└── AGENTS.md        # Regras de engenharia e comandos de validação
```

Comandos de validação:

```bash
go mod download
go test ./...
go vet ./... && test -z "$(gofmt -l .)"
go build -o bin/dnsbench ./cmd/dnsbench
```

## Licença

Distribuído sob a licença [MIT](LICENSE).
