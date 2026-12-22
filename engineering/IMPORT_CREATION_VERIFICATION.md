# CreateImportSession Application/Store 격리 검증

검증일: 2026-11-19. Go 선행 main `1cac35f7bf80e7629e5f4be216a949c1deb6d360`(Domain PR #94 병합),
Context `988ba63b9f0eecb8d9cdf83845964ea8d5d30029`의 [ADR-084 정본](https://github.com/refinvest-dev/context/blob/988ba63b9f0eecb8d9cdf83845964ea8d5d30029/docs/TRADING_REVIEW_IMPORT_CREATE_POLICY.md)을 기준으로 한다.
Core 참조는 기존 범위 조사 SHA `f7fe434a8d65d0d826d9750da0272cb04f8189a5`다. 작업 중 Core main의 외부 fast-forward
`a25422c12a781d854713defc2f9cf4169aed70e2`를 관측했으며 Core 코드를 수정하거나 새 head 전체를 재검증하지 않았다.

## 구현 범위

[30번 아키텍처](../docs/architecture/30-import-creation-admission.md)의 in-process Create와
[착수 계획](../docs/design/import-create-implementation.md)에 한정한다.
Command/Result·필수 authority/pin/ID/clock 주입·현재 Account/Book write Guard·namespace fence·bounded 원 receipt·Insert/Complete를 구현했다.
public HTTP/Worker·DB migration·실제 registry/default 승인 provider·Core consumer를 연결하지 않았다.
신규 Session Domain의 [선행 검증](IMPORT_SESSION_DOMAIN_VERIFICATION.md)은 당시 결과/실패를 보존한다.

## 실행 환경과 결과

Windows Go 1.27.3, `GOTOOLCHAIN=local`, `CGO_ENABLED=0`이다. PostgreSQL fixture는 loopback의
`refinvest_integration`만 허용하는 기존 testsupport를 사용하며 테스트마다 소유한 무작위 schema를 만들고 정리한다.
실제 환경 값/credential은 출력·커밋하지 않는다. fixture의 축소된 기존 관계 DDL은 테스트 코드 안에만 있으며 production migration 적용 증거가 아니다.

| 검사 | 실제 결과 |
|---|---|
| Application·pin codec·Domain·architecture 단위 | 174 test/subtest pass, 실패/skip 0, 8 package |
| 신규 PostgreSQL integration/importcreate | 최초 전체 33 test/subtest pass, 실패/skip 0, 1 package |
| 후발 요청의 winner pin 보존 경합 | 추가 1 test pass, 실패/skip 0 |
| format·module tidy diff·API/Worker build·vet | 통과, go.mod/go.sum 변경 없음 |
| 최종 관련 기능 회귀 | 552 test/subtest pass, 실패/skip 0, 19 package |
| 새 코드 줄바꿈 정리 | 위치 제거/struct 선언 정규화 후 AST·literal 비교 통과. 이후 의미 수정은 별도 코드 검토/테스트 |

test/subtest 합계이며 서로 겹치는 suite를 더해 고유 시나리오 수로 표시하지 않는다.
기존 PR #94의 Windows 전체 suite socket 실패는 선행 검증 문서의 당시 기록이며 이번 관련 회귀의 성공으로 소거하지 않는다.
이번 로컬 실행은 아래 범위의 CGO 없는 검사다. Linux 전체 repo/race 결과는 해당 PR의 정확 head CI에서 별도로 확인한다.

재현 명령(저장소 root, 안전한 전용 DB URL과 `TRADING_REVIEW_REQUIRE_DB=1`을 환경에서 공급):

```powershell
go test -count=1 -timeout=90s ./internal/modules/tradingrecord/importing/internal/application ./internal/modules/tradingrecord/importing/internal/adapter/importpins ./internal/modules/tradingrecord/internal/domain/... ./internal/architecture
go test -p 1 -count=1 -timeout=3m ./internal/modules/tradingrecord/tests/integration/importcreate
go build ./cmd/...
go vet ./...
go test -p 1 -count=1 -timeout=3m ./internal/modules/tradingrecord/... ./internal/bootstrap ./internal/platform/database ./internal/platform/identity ./internal/architecture
```

format은 변경 Go 파일의 gofmt 결과를 검사했다. module 검사는 LF 임시 modfile로 `go mod tidy -diff`를 실행해 원 파일을 보존했다.
CI는 기존 workflow의 `go test -race -count=1 -timeout=3m ./...`와 필수 PostgreSQL을 사용하며 이번 PR에서 workflow를 완화하지 않는다.

## 확인한 성질과 남은 수용

| CIS 계획 | 실제 수행한 부분 | 남은 부분 |
|---|---|---|
| A01/02 | 선행 생성 Domain 유지, Application ID/key/mode/TZ·100/101 scalar/invalid UTF-8·2^53 초과/최대 int64·metadata microsecond 저장 | HTTP malformed bytes/단독 surrogate 선제 거절·실제 API/DB 인계 |
| A03/04 | 매 호출 authority seam·실패/취소 시 Tx 전 중단·owner-filtered parent/ACTIVE/archive/tombstone·Tx 밖 provider/authority/ID 확인 | 실제 Member/위임/권위의 쓰기 선형화·전체 Guard graph |
| A05/06 | 8개 same-key 동시 요청에서 1 Session/1 mapping, 다른 소유 Book conflict·nil/empty ref·공백/NFC/NFD 차이·독립 UTF-8 byte fingerprint vector | Core/Web JSON escape·strict decode/relay 왕복·legacy 전체 vector |
| A07/08 | committed replay는 unavailable current provider를 호출하지 않음, 후발 loser는 winner policy/pin 보존, NULL mapping/손상 fp/pin/binding 거절·5 status와 raw-only generation replay | 실제 registry/canonical hash·legacy 누락 복구 정책·전체 상태의 Run/Artifact 관계 Restore |
| A09/10 | Complete 실패·deferred FK commit 실패에서 양 row rollback, Account 잠금을 기다리는 삭제를 pg_stat_activity에서 관측·삭제 commit 뒤 replay 차단 | 전체 writer/carrier/FK/unique/trigger graph·완전한 삭제 workflow/actual absence |
| A11/12 | missing/foreign/closed Scope·nested Runner 거절, 외부 의존성 Tx 밖 실행·commit 뒤 응답 유실 모사 후 same key 복구 | 이 Application의 실제 TCP commit UNKNOWN/아직 commit 가능한 Tx·panic/cleanup 장애·종료/재시작 ingress 복구 |

ACCEPTED 등 fixture는 상태/세대를 직접 진행시켜 **bounded creation receipt**의 replay만 검사한다.
전체 Aggregate 관계를 복원하거나 Validate/분석/공개 업무를 실행한 증거가 아니다.
응답 유실 테스트는 실제 commit 성공 뒤 callback 결과를 UNKNOWN으로 바꾸는 모사이며 TCP/DB commit 불명확 장애 실험이 아니다.
현재 Application에 자동 DB retry를 추가하지 않았다. UNKNOWN·취소/cleanup 오류를 일반 재실행으로 취급하지 않는다.

pin/authority provider는 synthetic이며 실제 registration·canonical hash/digest·Compute 지원 승인 증거가 아니다.
codec은 JSON 원문·case/duplicate/unknown key·UTF-8/surrogate·typed shape 검증을 수행하며, public body budget/보안 검증과 구분한다.
새 profile만 Store의 기존 policy column 100자 제약을 확인한다. 일반 공개 VersionIdentifier의 200자 입력 범위를 새 wire 제한으로 바꾸지 않는다.

전체 CIS-A01~12/TR-ACC, 실제 JWT/HTTP/Core relay/Compute E2E·성능/부하·운영 DB history·ID node/단일 writer·backup restore는 완료하지 않았다.
E2E를 실행하지 않았으며 계약 sync 성공도 새로 주장하지 않는다.

## 변경과 보존

제품 정책/정본·OpenAPI·migrations·기존 runtime route/job·의존성 파일을 변경하지 않았다.
환경/사용자 파일 20개 hash를 검사했으며 sibling의 수정/untracked 파일을 보존했다.
Core의 외부 clean main 갱신은 원 baseline과 분리해 기록하고 이 작업의 변경으로 포함하지 않았다.
현재 구현 상태/준비도·설계 지도·agent/아키텍처 진입점을 새 source/증거에 연결했다.
