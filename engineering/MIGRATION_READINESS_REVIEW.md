# Trading Review 구현·이관 착수 검토

조사일: 2026-11-08. Go `1037daf`, context `8aaebfd`, Core `272b6b9`, Compute `113b0e2`,
integration `75817f3`, Web `9354dfe`의 checkout과 로컬 환경을 대조했다.
[관측 증적](migration-readiness-evidence.json)에 전체 SHA·명령·결과·DB metadata를 기록한다.
이는 해당 시점의 준비도 검토이며 제품 계약 채택·배포·실제 인계 DB 승인 기록이 아니다.

## 판정과 착수 범위

**격리된 환경의 Go 업무 구현은 시작 가능하다. 기존 데이터의 쓰기 인계와 Core 경유 공개 연결은 보류한다.**
전체 아키텍처를 다시 설계할 사유는 발견하지 못했다. 문서 규약을 실제 command/SQL/auth로 구현하는 단계다.
모든 초안의 채택을 기다리며 Domain 구현까지 중단할 필요는 없으며, 각 기능에 해당하는 gate를 적용한다.

| 범위 | 현재 판정 | 다음 완료 조건 |
|---|---|---|
| Go 내부 Domain/Application·작은 Port 구현 | 착수 가능 | 21~26번 규약·기존 정본·단위 테스트 적용, 미확정 wire와 분리 |
| 로컬 설정·Snowflake 기반 구현 | 착수 가능 | env 우선순위/오류·시계/동시성 검증; node 운영·기존 ID 참조 별도 |
| Account/Book Store·쓰기 Guard | 격리 fixture에서 단계별 구현 가능 | 실제 column/version·공통 잠금 순서·Insert/Update/CAS·멱등 접수 검증 |
| Go HTTP 업무 조회·Core proxy 연결 | 보류 | ADR-074 계약 채택 검토, Core issuer/authority와 Go production 인증 연결 |
| Go 포함 E2E | 보류 | 필수 계약 동기화 복구, Go revision/snapshot·process harness 연결 |
| 기존 데이터 migration/baseline·쓰기 인계 | NO_GO 유지 | 실제 대상 history/catalog·소유권·legacy ID·복구·기존 Worker 중단 증적 |
| 복합 재처리 공개 | 후속 기능 gate | ADR-073 결과 보유/ACK 창 확정과 R2/A2 단일 Tx 검증 |

## 문서와 실제 코드

[현재 구현](IMPLEMENTATION_STATUS.md), [설계 진입점](../ARCHITECTURE.md), [이관 계획](MIGRATION_PLAN.md),
[저장 inventory](CORE_PERSISTENCE_INVENTORY.md), [DB 인계](DATABASE_HANDOVER.md),
[Core 인증 후속 계획](CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)을 source와 대조했다.

- cmd/bootstrap/config/logging·production Runner/Scope·probe/drain/join은 구현돼 있다.
- Account/Book ownerquery는 in-process facade/Reader와 owner/parent/tombstone 검증까지다. HTTP에는 미연결이다.
- Worker는 ready 503인 standby다. production Analysis/Workflow·쓰기 Aggregate/Store·Snowflake generator·
  durable dispatch/publication/ACK job은 아직 구현되지 않았다. 실험 코드를 production 구현으로 세지 않는다.
- 중첩 internal/import 검사와 작은 소비자 계약 방향은 현재 Go 구조에 맞다. Reader의 실제
  `adapter/outbound/persistence/ownerquery` 경로는 목표 구현 대상별 `postgres` 규약과 drift가 있으며 별도 refactor다.
- ADR-072는 분리 기준이다. ADR-071/073/074는 DRAFT이며 문서 merge나 실험 성공으로 활성화하지 않는다.

## 실제 검증

로컬 portable Go 1.27.3을 사용했다. `CGO_ENABLED=0`, `GOPROXY=off`, `GOSUMDB=off`로 실행하고
DB 테스트 환경변수를 제거했다. 기본 PATH에는 Go가 없으므로 새 shell에서 그대로 `go`를 사용할 수는 없다.

```sh
go build ./cmd/...
go vet ./...
go test -count=1 -timeout=90s -json ./internal/platform/config ./internal/platform/logging ./internal/modules/tradingrecord/internal/domain/... ./internal/modules/tradingrecord/internal/application/... ./internal/architecture
```

모두 PASS. 선별 테스트 pass event 29개/말단 27개, skip 0개다. 서버·DB fixture를 시작하지 않았다.
이 결과는 local 전체 PostgreSQL/race 검사나 서비스 E2E 성공을 뜻하지 않는다.

Go 기준 main의 [CI](https://github.com/refinvest-dev/trading-review-api/actions/runs/42482375856)는 success다.
해당 workflow는 Ubuntu/PostgreSQL 17에서 build/vet/필수 DB·race 검사를 수행한다.
Core 기준 main의 [CI](https://github.com/refinvest-dev/core-api/actions/runs/42193270988)도 success지만
현재 cross-repository 문서 일치나 새로운 Go proxy 경로를 검증한 것은 아니다.
Compute 기준 SHA의 Actions run은 조회 결과 0건이다. 이를 실패 또는 성공으로 추정하지 않는다.

## 계약 전파 실패

integration에서 다음 필수 검사를 실제 실행했으며 exit 1이다. 이 상태에서는 E2E를 진행하지 않는다.

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts/verify-contract-sync.ps1 -IncludeWeb
```

Core/Compute/Web의 OpenAPI snapshot 5개 비교는 PASS했지만 Core 문서 검사에서 중단됐다.

| 종류 | context 기준 파일 |
|---|---|
| 내용 불일치 3개 | `docs/DECISIONS.md`, `docs/TRADING_REVIEW_API.md`, `docs/TRADING_REVIEW_SERVICE_BOUNDARY.md` |
| Core snapshot 누락 4개 | `docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md`, `docs/TRADING_REVIEW_DELEGATION_KEY_OPERATIONS_DRAFT.md`, `docs/TRADING_REVIEW_MEMBER_AUTHORITY_DRAFT.md`, `docs/TRADING_REVIEW_OWNER_QUERY_CONTRACT_DRAFT.md` |

별도로 `scripts/contract_sync.py verify-revisions`에 현재 context/Core/Compute/integration/Web 경로와
`--include-web`을 전달했지만 다음 context 파일이 manifest에서 미분류여서 exit 1이었다.

- `fixtures/trading-review-member-authority-draft/authority-cases.json`
- `openapi/drafts/trading-review-member-authority.yaml`
- `openapi/drafts/trading-review-owner-query.yaml`

따라서 provenance/후속 fixture 단계까지 전체 동기화가 통과했다고 보고할 수 없다.
초안 파일을 정식 runtime API로 승격시키지 않고, 명시적인 draft 검증/전파 또는 informational 정책으로 분류한다.
현재 manifest에는 Go 저장소도 없다. Go snapshot namespace·CONTEXT_REVISION·golden vector·candidate/evidence SHA와
start/stop/status를 추가하는 작업은 기존 실패 복구와 구분한다.

context에서 owner-query draft·Member authority draft·Normalization result integrity V1/V2의
4개 Python 정적 검사는 PASS했다. 이는 서명/Core DB/TLS/실제 HTTP 또는 E2E 검사가 아니다.
integration 기준 SHA의 [Contract sync CI](https://github.com/refinvest-dev/integration/actions/runs/42453330891)는 failure다.
원격 CI와 로컬 검사의 실패 원인이 모두 같다고 가정하지 않는다.

## 환경과 DB 관측

| 항목 | 실제 관측 | 영향 |
|---|---|---|
| Go toolchain | portable 1.27.3, 기본 PATH에는 없음 | IDE/shell 또는 harness의 명시적 toolchain 경로 필요 |
| Core Java | 설치 JDK 25.0.1, source toolchain 25 | 버전은 일치; 이번에 Gradle build/test는 미실행 |
| Compute | Python 3.11.5 venv와 주요 package metadata 확인 | import/startup·실제 Compute 접속 가능 여부는 미검증 |
| Go `.env`/`.env.example` | 파일 모두 존재, 조사 시 각각 0 bytes | 필수 `TRADING_REVIEW_DATABASE_URL` 미기재; 실제 값은 비공개로 설정 |
| 설정 로딩 | process env만 읽음, dotenv 자동 loader 없음 | 파일 작성만으로 기동 설정이 적용되지 않음; process env 공급은 가능 |
| DB client/server | psql 17.6 / integration server 16.4 | CI PostgreSQL 17과 별도 관측; 버전 차이만으로 비호환 판정하지 않음 |

DB는 loopback의 `refinvest_integration`만 연결했다. `REPEATABLE READ READ ONLY`와
statement timeout을 적용해 catalog/column/FK/filename 장부만 조회했다. 제품 row는 읽지 않았다.
이 DB가 실제 development/production 인계 대상과 같다고 가정하지 않는다.

- public의 `trading*` 테이블은 41개다. source migration의 CREATE 소유권과 대조하면 Core TradingReview 24개,
  Compute 17개이며 미분류 0개다. **Compute의 `trading_review_jobs`·`trading_analytics_jobs` 등은 Go 이전 대상이 아니다.**
- Core source의 TradingReview migration은 15개이며 전체 Core migration은 V1~V21로 다른 feature 번호가 섞인다.
  관측 public에는 source V13/V14의 삭제 checkpoint/task 테이블 8개가 없다. 실제 대상 catalog와 전체 DDL 비교가 필요하다.
- public Flyway history는 없고 filename-only 장부에는 V1~V10이 있다. 파일명 장부는 checksum이나
  V13 이후 SQL 미실행을 증명하지 않는다. 이 관측만으로 replay/baseline/repair하지 않는다.
- Account/Book ID는 bigint, LedgerRevision/NormalizationRun ID와 Book의 latest revision 참조는 uuid다.
  신규 Snowflake 정책은 기존 UUID와 자동 호환되지 않는다. 기존 값 보존과 신규 ID 저장·wire/hash/lineage 연결을 설계한다.
- `members`를 참조하는 FK 4개가 있다. Member DDL/DML·인증 권위는 Core 소유로 유지하며 탈퇴/삭제 연계를 검증한다.
  Core V1의 `members` 보조 생성문도 Go migration으로 그대로 복사하지 않는다.

## 실제 연결 전 남은 경계

Core/Go dual-write는 요구하지 않는다. 중단 배포 후 Core를 인증·중계로 다시 켜는 경우에는 기존 TradingReview
controller/application/worker가 함께 재활성화되지 않는 구성이 필요하다. 현재 source에는 Compute scheduler flag,
deletion/retention 각각의 flag가 있고 일부는 기본 enabled다. spool sweeper에는 개별 조건 annotation이 없다.
단일 Compute flag만 끄면 전체 TradingReview가 중단됐다는 증거가 되지 않는다. 실제 Core 부팅/bean·route 검증은 미실행이다.

Core의 issuer/authority·회원 권위 상태·전용 service 인증과 Go production verifier는 후속 구현이다.
Go가 Member 테이블을 직접 읽거나 임의 OwnerID를 인증된 principal로 취급해 HTTP를 먼저 연결하지 않는다.
Compute AGENTS의 호출자 설명도 현재 Core만 명시하므로 ADR-072의 Go 호출자와 정렬하고 credential/최소 권한을 검증한다.
이는 현재 shared-key transport가 Go 호출을 실제 거절한다고 확인했다는 뜻은 아니다.

Object/암호화 키·기존 grant·진행 중 Run/Attempt/Lease/ACK의 접근/복구와 실측 request timeout/job deadline은
이번에 검증하지 않았다. 브라우저 연결 취소와 durable 작업 취소·오류/trace/멱등성은 기존 정본을 보존하며 실제 wire와 함께 검증한다.

## 권장 후속 작업 단위

1. **계약 검사 복구**: integration에서 신규 draft 파일 분류 → Core snapshot/revision 전파 → 필수 전체 검사 PASS.
   정본 내용이나 DRAFT 채택 상태를 검사 통과 목적으로 바꾸지 않는다.
2. **Go 첫 쓰기 기반**: dotenv loader/example, Snowflake generator·node 운영 선택, Account/Book New/Restore·Store·
   Guard·CAS/멱등 접수를 실제 소비자 순서로 나눈다. 격리 schema에서 검증하고 현재 public/실제 대상 DB에는 적용하지 않는다.
3. **공개 연결 기반**: ADR-074 채택 검토 → Core issuer/authority → Go 인증·owner query HTTP → Core proxy.
   Go snapshot/revision·process harness를 마련하고 필수 검사 뒤 E2E를 수행한다.
4. **실제 이관 리허설**: 대상 history/catalog·소유 table/index/FK·ID·object/key·미완료 작업 inventory,
   제한된 복구 범위와 기존 Core 업무 비활성 증거를 확보한 뒤 baseline/변경 적용을 별도 결정한다.

1번과 독립적인 2번의 단위 구현은 병행 가능하다. 3번의 미확정 인증·wire와 4번의 DB 인계를 우회하지 않는다.
이번 검토에서는 서버 기동, local 전체 DB/race 테스트, E2E, migration 적용, 사용자 데이터 변경을 하지 않았다.
사용자 `.env`·`.env.example`·`.gitignore` 변경은 그대로 보존했다.
