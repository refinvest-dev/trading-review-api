# Trading Review Go — agent instructions

이 저장소는 독립 Trading Review Go API/Worker를 소유한다. 제품 정본은 `../../context`,
실행 조합·E2E는 `../../integration`이다. sibling checkout을 runtime dependency나 submodule로 넣지 않는다.

## 읽기 순서와 문서 소유권
1. 이 문서, `docs/GIT_WORKFLOW.md`, `ARCHITECTURE.md`, context `docs/DECISIONS.md`의 ADR-072.
2. context `docs/TRADING_REVIEW_SERVICE_BOUNDARY.md`, `docs/DOMAIN.md` 및 해당 TRADING_* 정본.
3. Go 코드/패키지 설계는 `docs/architecture/11-go-design.md`를 읽는다.
4. 변경에 해당하는 `docs/architecture/` 문서와 `engineering/MIGRATION_PLAN.md`.

제품 불변식·공개 계약 변경은 context에서 먼저 한다. Go 구현 규칙은 이 저장소에서 관리한다.
현재 context는 sibling checkout으로 읽는다. 아직 snapshot 동기화나 CONTEXT_REVISION을 구축한
상태가 아니므로 핀·검사 성공을 주장하지 않는다. ADR-071은 초안이며 구현 요구사항이 아니다.

## 강제할 경계
- Module First: tradingrecord, analysis, 상위 workflow. 불필요한 빈 패키지 생성 금지.
- analysis는 tradingrecord 공개 contract만 사용한다. tradingrecord는 analysis를 import하지 않는다.
- bootstrap은 module.go의 공개 조립 API만 사용한다. 업무 코드가 모듈 root handle을 받지 않는다. 중첩 internal을 직접 import하지 않는다.
- domain은 HTTP/SQL/SDK/adapter/application을 모른다. application은 구체 adapter를 모른다.
- 모듈 간 계약에 Aggregate, pgx.Tx, persistence row, HTTP DTO를 노출하지 않는다.
- 의존 import 세부 기준은 `docs/architecture/10-dependency-rules.md`, 조립은 `docs/architecture/09-composition.md`를 따른다.
- platform은 기술만 소유한다. Scope Guard·소유권·발행 정책은 업무 모듈 소유다.
- 공통 BaseAggregate/BaseRepository, 사용하지 않는 port/adapter를 선제 도입하지 않는다.

## 정합성
- Record/Analysis 원자적 변경은 동일 실제 PostgreSQL Tx에 참여한다.
- WithinTx/Context 주입 방식은 미확정이다. 구현 전 transactions 문서의 비교·gate를 통과한다.
- 외부 Compute/Storage 호출은 DB Tx 밖에서 수행한다. callback 내 비동기 DB 작업 금지.
- 사용자 소유권과 현재 Scope Guard를 모두 검증한다. Worker도 발행 전 재검증한다.
- 입력·결과·version/hash는 정본 vector로 검증한다. float64로 금액·큰 ID를 손실시키지 않는다.
- ACK는 결과 disposition과 outbox의 Commit 이후 전송한다.
- Raw-only 삭제와 Book 삭제를 혼동하지 않는다. 재처리 R2/A2는 함께 공개한다.

## 작업 완료
문서 작업은 링크·정본 충돌·diff를 검사한다. 코드 생성 이후 format/vet/unit/import-boundary 및
변경에 필요한 PostgreSQL 테스트를 실행한다. E2E 전 integration 계약 동기화 검사가 필수다.
아직 존재하지 않는 명령·테스트·서버를 실행했다고 보고하지 않는다. 실패·미실행을 구분한다.
테스트 DB는 integration 전용이다. 기존 사용자 데이터 DB를 테스트 초기화 대상으로 사용하지 않는다.

## Go 코드 검토

인터페이스는 실제 소비자 기준으로 작게 만들고 모든 Use Case에 강제하지 않는다. 함수 주입도
허용하되 adapter→application 구현 의존은 피한다. zero value/복사/typed nil/오류 wrapping,
goroutine join/stream Close/context 수명 규칙은 Go 설계 문서를 따른다.

## Git 작업

브랜치/커밋/PR은 [GIT_WORKFLOW.md](docs/GIT_WORKFLOW.md)를 따른다. 저장소명이 아닌 기능
scope를 사용하고 의미 단위로 커밋한다. main 직접 push와 에이전트의 PR merge는 수행하지 않는다.
