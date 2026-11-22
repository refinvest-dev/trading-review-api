# Snowflake 기존 state 전용 발급 — 구현 검증

작성일: 2026-11-23. 기준 main `2e84e38aea5eaf14445d440da328cb52a7f7a30f`.
[ADR-0006](../docs/adr/0006-explicit-snowflake-state-provisioning.md)의 첫 구현 단위이며
[정책 검토](SNOWFLAKE_LIFECYCLE_POLICY_REVIEW.md) 당시의 자동 INSERT source를 대체한다.
운영 초기화/seed·DB 인계·runtime 활성화 완료 기록이 아니다.

## 변경과 책임

- [Snowflake.Next](../internal/platform/identity/snowflake.go)는 INSERT 없이 기존 row를 SELECT FOR UPDATE한다.
  pgx.ErrNoRows는 ID=0·기존 ErrState다. NewSnowflake는 무 I/O이며 삭제된 row를 다음 호출/재생성자가 복구하지 않는다.
- 기존 epoch 2024-01-01 UTC·41/10/12 bits·양의 int64·명시 node/timeout·per-ID 실제 Tx·lock 뒤 DB clock·UPDATE 1건·commit 뒤 반환을 유지했다.
  오류 시 ID=0이며 UNKNOWN/cleanup 불확실성은 기존 ErrUncertain이 cancellation보다 우선한다.
- [composition/identity.go](../internal/modules/tradingrecord/internal/composition/identity.go)는 실제 세 소비자 Account/Book/Import의 ID 준비 오류만 변환한다.
  취소/기한 초과는 보존하되 불확실성과 private 기술 원인은 각 command의 기존 ErrUnavailable로 분류하고 partial ID를 폐기한다.
  ID 준비는 업무 Tx 전이므로 이를 업무 OutcomeUnknown·입력 오류로 해석하지 않는다. provider 오류 변환은 별도다.
- Account/Book fixture는 test setup SQL에서 node를 명시 준비한다. 생성자/helper의 암묵 provisioning은 없다.
  신규 port/Domain/Application/Store 계약·SQL migration·공개 오류/wire/hash·dependency·env·bootstrap/HTTP/Worker는 변경하지 않았다.

## 수용 기준별 실제 범위

[35번 수용 계획](../docs/architecture/35-snowflake-allocation-lifecycle.md)의 ID를 유지한다.

| ID | 실제 수행과 한계 |
|---|---|
| SFL-A01 | table 존재/row 부재→정확한 0·ErrState, 별도 connection에서 row 수 0 확인 |
| SFL-A02 | 명시 (-1,0)와 과거 seed에서 발급·다른 connection의 commit 상태·새 인스턴스/같은·다른 node 동시 발급 기존 회귀 통과. seed는 synthetic fixture이며 legacy inventory 증거가 아님 |
| SFL-A03 | 정상 발급 뒤 row 삭제, 기존/새 generator 모두 0·ErrState·미재생성. constructor/probe 초기화 없음. 유효한 과거 값 reset 검출 증거는 아님 |
| SFL-A04 | 순수 계산의 clock/state 범위·sequence 소진과 실제 PG의 nested/foreign·취소·lock wait/cleanup 회귀 통과. closed scope는 기존 Runner/오류 분류 시험 범위이며 신규 allocator 전용 폐기 Context 주입은 하지 않음 |
| SFL-A05 | 명시 준비된 row의 UPDATE 뒤 deferred AFTER UPDATE constraint trigger가 commit 단계에서 실패→ID=0·ErrUnavailable. 다른 connection에서 원 (-1,0) rollback 확인, trigger 제거 후 재발급 성공 |
| SFL-A06 | ErrState/raw 원인 비노출·commit UNKNOWN/rollback cleanup 우선순위의 unit 및 기존 Runner 회귀 통과. 이번에 allocator의 실제 TCP commit-loss 장애를 새로 주입하지 않음 |
| SFL-A07 | 준비된 seed에 INSERT 차단 BEFORE trigger 설치, 수동 INSERT ON CONFLICT가 거절되는 것을 확인한 뒤 Next가 UPDATE/commit으로 성공. 실제 SELECT/UPDATE 전용 role/GRANT·운영 ACL 시험은 미실행 |
| SFL-A08 | Account/Book/Import의 ID 오류와 uncertainty+cancel에서 zero Result·기존 안전한 오류·업무 UNKNOWN 아님·부분 저장 없음 확인. 실제 allocator로 state 삭제 후 known key는 기존 receipt replay/Next 미호출, new key는 Unavailable·row 미복구 |

SFL-A05는 test-only sequence의 비트랜잭션 is_called를 다른 connection에서 읽어 deferred trigger/commit 도달을 입증한다.
missing row에서 조기 실패한 것을 commit 실패로 세지 않는다. 이 sequence/trigger는 임시 fixture에만 존재한다.
UPDATE를 건너뛰는 test trigger로 영향 행 0건→ID=0·ErrState·원 state 보존도 확인했다.

## 실행 검사

Go 1.27.3·Windows·CGO_ENABLED=0. DB는 loopback refinvest_integration의 test-owned 고유 schema만 사용했다.
DB URL/credential은 출력하지 않았다. pass 수는 go test -json의 Test pass event 수로 subtest를 포함한다.

| 검사 | 결과 |
|---|---|
| identity/composition 및 Account/Book/Import Create 통합 대상 5 packages | 199 pass, fail/skip 0 |
| 전체 go test -json -count=1 -p=1 -timeout=3m ./... | 1398 pass, fail/skip 0 |
| 별도 architecture 검사 | 31 pass, fail/skip 0 |
| go build ./cmd/...·go vet ./... | 성공 |
| 전체 Go format | 224 files, checkout newline 정규화 후 gofmt 일치 |
| 임시 modfile의 go mod tidy -diff | 차이 없음, 원 go.mod/go.sum 보존 |

대상 검사 후에는 새 테스트의 callback/의미 구간 줄바꿈만 정리했고 최종 전체 검사는 그 뒤 실행했다.
이전 [installer 검증](IMPORT_PIN_INSTALLER_VERIFICATION.md)의 Windows 병렬 Winsock 실패 기록을 삭제하거나 해결됐다고 보지 않는다.
이번 local 전체 검사는 처음부터 -p=1을 사용했다. Linux/race·필수 PostgreSQL 검사는 최종 PR head CI에서 별도 확인한다.
문서 상대 링크/anchor·고정 source·공백/변경 범위와 사용자/환경 파일 20개 hash·다른 저장소 변경 보존도 검사한다.
로컬 helper/log는 integration의 ignored .integration-data에만 보관하며 제품 증거 정본으로 복제하지 않는다.

## 계속 남은 조건

일반 Next의 missing row 거절은 valid 과거 state UPDATE/reset·오래된 backup/clone을 현재 row 하나로 판별하는 기능이 아니다.
운영 registry·원 발급/미사용/외부 노출 high-water·원 writer fence·단조성/권한·backup/WAL·data/state 일관성·복구 승인은 별도다.
신규 준비/legacy seed 도구·실제 target/history/migration·제한 role/GRANT·실제 운영 부하/SLO는 실행하지 않았다.

[IRT-G01~05](../docs/design/import-pin-runtime-integration.md)의 실제 build/report/승인 공급·authority/consumer·DB 인계·runtime 준비는 열려 있다.
다음 격리 단위는 해당 문서의 pin config/명시적 bootstrap 연결이며 실제 업무 route 활성화로 확대하지 않는다.
HTTP/JWT·Core/Compute/Web/E2E·운영 DB/ID 인계는 이번 검증에 포함하지 않는다.
