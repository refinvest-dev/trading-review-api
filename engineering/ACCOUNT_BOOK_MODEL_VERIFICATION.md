# Account/Book 모델·Snowflake 기반 검증

구현/검증 기간: 2026-11-08~09. base Go main `b0f1e548069d868013a3bd930c2c6cf15b2f8511`, context `8aaebfd638bec8c6463250436fe41dd1acb42865`.
상태: Domain 모델·기술 ID allocator의 검증. creation Store/HTTP·실제 DB 이관·배포 완료가 아니다.

## 실제 구현

- [Account/Book 모델](../docs/architecture/27-account-book-models.md): 명시 ID/시간, New/Restore/private validate,
  candidate rename/no-op·version 보존·Snapshot pointer 복사, 기존 Scope 읽기 정책 유지.
- [Snowflake ADR-0002](../docs/adr/0002-durable-snowflake-allocation.md): node별 durable 상태·fresh DB clock·commit 이후 ID 반환.
- IANA 이름 598개를 Go 1.27.3 SDK에서 고정했다. [생성 도구](../scripts/update-timezone-names.py)는 이름만 읽으며 runtime I/O는 없다.
- 운영 node·legacy seed·metadata table의 migration/runtime wiring은 미적용이다. 빈 table을 기존 데이터에 안전하다고 승인하지 않았다.

## 실제 실행한 검사

portable Go 1.27.3/Windows, CGO_ENABLED=0, GOPROXY=off/GOSUMDB=off.

```sh
gofmt -w <이번 변경 Go 파일>
go build ./cmd/...
go vet ./...
go test -count=1 -timeout=90s -json ./internal/modules/tradingrecord/internal/domain/... ./internal/architecture ./internal/platform/identity -run 'Test(Pure|Production|Forbidden|Domain|Account|Book|Name|Timezone)'
go test -count=1 -timeout=3m -json ./internal/platform/identity
python scripts/update-timezone-names.py --goroot <Go-SDK-root> --check
```

format/build/vet PASS. 순수 검사 pass event 56개/말단 52개, skip 0.
PostgreSQL 명령은 총 9개 PASS(같은 순수 3개 포함); 실제 DB 시나리오는 6개이며 skip 0.
두 명령의 겹치는 테스트를 합쳐 서로 다른 테스트 수로 보고하지 않는다.

| 실제 PostgreSQL 검증 | 결과 |
|---|---|
| 다른 connection에서 반환 ID의 state 관측·새 allocator/pool 재생성 | commit 상태 일치·이전 ID보다 증가 |
| 같은 node, 두 pool, 32 goroutine의 64개 발급 | 중복/유실 0 |
| 미래 high-water state·누락 schema | 역행 오류/Unavailable, 반환 ID 0, 자동 table/fallback 없음 |
| 중첩 Runner·다른 pool Runner | 거절, 반환 ID 0 |
| row lock + 75ms caller deadline·취소 | 실제 Context 만료·ID 0, cleanup 실패 관측 시 ErrUncertain 우선, 같은 allocator/pool로 복구 |
| deferred FK로 allocation commit 실패 | ID 0·state row rollback, 제약 해소 후 발급 |

순수 vector는 Core 호환 epoch/node/sequence·int64 최대값·범위·sequence 소진을 확인했다.
UNKNOWN/cleanup 우선순위·raw 원인 숨김은 순수 분류 검사이며 이 allocator의 실제 네트워크 commit-UNKNOWN
주입을 수행한 것은 아니다. 기존 Runner 장애 검증을 운영 수용 완료로 확대하지 않는다.
이전 JVM 모델과 Unicode 길이/tzdb catalog 차이, metadata 저장 precision은 실제 인계 compatibility에 남겨둔다.

## DB·운영 안전 범위

기존 helper가 loopback/refinvest_integration을 확인하고 무작위 `tr_tx_*` 소유 schema만 생성·정리했다.
새 table은 그 fixture 안에만 만들었다. public table/회원 데이터·Object/key·migration/baseline을 변경하지 않았다.
개인 .env는 hash로 보존을 확인한다. Linux 전체 PostgreSQL/race는 PR CI에서 별도 확인한다.
현재 API probe/ownerquery·Worker standby는 그대로이며 business route·ID 발급 runtime 등록은 없다.

## 전체 CI에서 확인한 기존 취소 경합

기존 Member authority 실험은 HTTP 응답이 caller 취소와 겹칠 때 header/body 검증의 직접 ErrUnavailable
반환이 취소를 가릴 수 있었다. 실험 Client.Check의 반환 경계에서 현재 caller Context를 확인하고
취소된 요청의 Decision을 비운다. production 인증·DRAFT 계약/키 정책을 활성화하지 않는다.
네트워크 없는 header/body 재현은 원본 코드에서 실패했고 수정 후 10회 반복 PASS다.
기존 실제 TLS cancellation/RPC budget·handler join 검사도 3회 반복 PASS다. 실행 명령:

```sh
go test -count=10 -run TestCallerCancellationWinsResponseValidationRace ./experiments/memberauthority/internal/authority
go test -count=3 -run TestCancellationAndRPCBudgetJoinCooperativeRequest ./experiments/memberauthority
```
