# Trading Review API

Go 기반 독립 Trading Review API/Worker 저장소다. 기술 실행 기반·production TransactionRunner와
업무 기능별 조립과 실제 PostgreSQL 검증용 CI를 제공한다. 구현 및 인계 상태는 [구현 현황](engineering/IMPLEMENTATION_STATUS.md)을 따른다.

- 시작: [AGENTS.md](AGENTS.md), [ARCHITECTURE.md](ARCHITECTURE.md)
- 제품 정본: `../../context`
- 실행/E2E: `../../integration`
- 현재 구현/검증·잔여 gate: [IMPLEMENTATION_STATUS.md](engineering/IMPLEMENTATION_STATUS.md)
- 이관 계획: [MIGRATION_PLAN.md](engineering/MIGRATION_PLAN.md)

기존 PostgreSQL을 재사용하며 Trading Review 관련 테이블·Artifact만 Go 소유로 이전한다.
초기 Web → Core → Go, 이후 Web → Gateway → Go이며 HTTP/JSON을 사용한다.
Compute 계산·Member·Strategy·Backtest 소유권은 이전하지 않는다.

## 실행 기반

[실행 방법·환경 변수·운영 endpoint·종료 규칙](docs/architecture/16-runtime-foundation.md)을 먼저 읽는다.
Go 1.27.3에서 `go build ./cmd/...`로 API/Worker를 빌드한다. 프로세스 실행에는 private 환경의
`TRADING_REVIEW_DATABASE_URL`이 필요하다. 실행 디렉터리의 `.env`를 선택적으로 읽으며 process 환경변수가
우선한다. [.env.example](.env.example)을 참고해 private 값을 설정한다. 상세 구문·오류 정책은 위 실행 문서를 따른다.

API는 기본 `127.0.0.1:8091`의 `/livez`, `/readyz`만 제공한다. Worker는 기본
`127.0.0.1:8092`에서 live 200/ready 503인 standby다. 준비된 저장소의 [raw upload 복구 모드](docs/architecture/16-runtime-foundation.md#raw-upload-recovery-worker)나
[Book 삭제 모드](engineering/BOOK_DELETION_WORKER_RUNTIME.md)를 명시할 수 있다.
DB readiness가 제품 인증·schema·migration 준비를 보장하지 않는다.

[검증 기록](engineering/RUNTIME_FOUNDATION_VERIFICATION.md)에 로컬 Windows 실패와 Linux CI의
범위·미검증 항목을 구분한다. runtime URL과 테스트 전용 URL을 혼용하지 않는다.

## 첫 업무 조회

[Account/Book 소유자 단건 조회](docs/architecture/17-account-book-owner-queries.md)는 in-process
capability로 구현했다. 현재 HTTP mux에는 연결하지 않았다. 실제 principal/wire·archive 의미와
migration 인계는 후속 gate다. [검증 기록](engineering/ACCOUNT_BOOK_OWNER_QUERY_VERIFICATION.md)을 따른다.

## 계약·인계 준비

[18번 검토 문서](docs/architecture/18-owner-query-contract-handover.md)에 context ADR-074 초안의
승격 조건과 Go 연결 순서를 둔다. [DB 조사](engineering/OWNER_QUERY_HANDOVER_REVIEW.md)는
source 21개와 public filename 장부 10개를 구분하며 baseline/migration 적용을 보류한다.

## Member authority 검증 준비

[19번 설계](docs/architecture/19-member-authority.md)와 [TLS 실험 보고서](engineering/MEMBER_AUTHORITY_SPIKE.md)에
context 권위 확인/키 운영 초안과 Go의 실제 TLS binding·장애/취소·credential 교체 검증을 연결했다.
synthetic delegation 실험이며 JWT/Core authority 구현·production 인증을 활성화하지 않는다.

## 실제 위임 서명 검증 실험

[20번 설계](docs/architecture/20-delegation-ingress.md)와 [검증 기록](engineering/DELEGATION_SIGNATURE_SPIKE.md)에
실제 RSA 서명·service actor 결속·TLS authority 연결을 기록했다. 테스트용 issuer이며 Core issuer/권위 DB가 아니다.
ADR-074 DRAFT·production route 미연결과 baseline NO_GO는 유지한다.
