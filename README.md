# Trading Review API

Go 기반 독립 Trading Review API/Worker의 설계 저장소다. 현재는 문서 단계이며 서버·go.mod·CI는 없다.

- 시작: [AGENTS.md](AGENTS.md), [ARCHITECTURE.md](ARCHITECTURE.md)
- 제품 정본: `../../context`
- 실행/E2E: `../../integration`
- 이관 계획: [MIGRATION_PLAN.md](engineering/MIGRATION_PLAN.md)

기존 PostgreSQL을 재사용하며 Trading Review 관련 테이블·Artifact만 Go 소유로 이전한다.
초기 Web → Core → Go, 이후 Web → Gateway → Go이며 HTTP/JSON을 사용한다.
Compute 계산·Member·Strategy·Backtest 소유권은 이전하지 않는다.
