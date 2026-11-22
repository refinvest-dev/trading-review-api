# Import pin UNKNOWN — 원 namespace 복구 격리 검증

기준일: 2026-11-22. Go main `b2fef086b7cecb1a1e39ffc10ca30dd1f5cdf082`(#106 병합), Context `61f29035bbb1547af0be4a6d98a1f99f600d4828` 기준이다.
[Origin SQL 검증](IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)의 IPS-A06 후속이며 [동일 실험 package](../experiments/importpinorigin/README.md)에 `_test.go` 세 개를 추가했다.
production Runner·실제 Store/Port/provider·migration·HTTP/오류 code는 변경하지 않았다. A06의 **합성 native/namespace fixture 범위**를 검증한 결과다.

## 구현과 실제 환경

로컬 Go 1.27.3/Windows·CGO disabled, PostgreSQL 16.4의 loopback `refinvest_integration`에서 실행했다.
기존 안전한 postgres.Open의 고유 schema/실제 DB identity·fallback host 검사를 사용하며 자기 schema만 정리한다.
DB URL/credential은 보호된 환경에서 메모리로 전달했다. public/Core/Compute 업무 row·migration history·환경 파일은 수정하지 않았다.

| 파일 | 역할 |
|---|---|
| transport_test.go | 실제 TCP socket의 test net.Conn wrapper·세 commit 장애·유한 frame parser·실패 scope/connection 폐기 관측 |
| recovery_test.go | 원 owner/key/fingerprint·현재 Guard·원 receipt만 확인. 신규 Session/출처/ID/provider를 생성/호출하지 않는 복구 probe |
| unknown_test.go | 미전송/응답 유실·취소·살아 있는 commit/조회 miss·probe deadline·owner/fingerprint/Guard 부정 대조 |

[기존 transport 시험](https://github.com/refinvest-dev/trading-review-api/blob/b2fef086b7cecb1a1e39ffc10ca30dd1f5cdf082/experiments/transactions/internal/txscope/transport_test.go)의 bounded 응답 차단 방식을 좁게 적용했다.
중첩 internal을 우회 import하거나 공통 runtime 장애 패키지를 만들지 않았다. 별도 go.mod/서버/proxy 서비스를 추가하지 않았다.
[production Runner](https://github.com/refinvest-dev/trading-review-api/blob/b2fef086b7cecb1a1e39ffc10ca30dd1f5cdf082/internal/platform/database/runner.go)와 선행 receiptTx를 그대로 소비한다.

## 장애와 관측

| 상황 | 실제 관측/확인 |
|---|---|
| COMMIT 전송 전 socket 오류 | callback은 한 번만 실행되고 caller는 UNKNOWN/zero result를 받음. 서버 측 원 Tx 정리 뒤 원 unique fence를 통과한 복구 probe는 receipt 부재를 반환하고 임시 mapping도 rollback. Session/Origin/archive를 재생성하지 않음 |
| 서버 COMMIT 응답 차단 | 실제 CommandComplete COMMIT·ReadyForQuery idle을 wrapper에서 확인한 뒤 pgx에는 응답을 전달하지 않음. caller는 UNKNOWN/zero result, 새 연결의 원 namespace 복구는 원 Session·pin/policy·manifest/profile/evidence/terms binding을 그대로 반환 |
| commit 뒤 request 취소 | 실제 서버 COMMIT 확인 뒤 원 request Context를 취소. 해당 Context를 복구에 재사용하면 취소 오류. 별도 유효 Context로 원 결과를 복구 |
| 이전 backend가 아직 commit 가능 | deferred trigger/advisory lock으로 실제 COMMIT을 정지. COMMIT bytes 전송 후 test wrapper는 client 응답 경로와 후속 CancelRequest/Terminate를 차단하고 DB-side socket은 보유. caller가 UNKNOWN을 받은 뒤에도 pg_blocking_pids로 원 backend 대기를 확인 |
| 조회 miss·복구 probe deadline | 위 backend가 살아 있을 때 별도 pool의 Session/Origin/mapping/archive 조회는 모두 0건. 원 key를 claim하는 probe가 원 backend에 실제로 막힘을 확인한 뒤 유한 deadline 만료. 부재/새 접수로 바꾸지 않으며 zero result·deadline 원인을 유지 |
| 늦은 commit 뒤 복구 | 다음 복구 probe도 같은 원 fence에서 대기. blocker 해제 후 원 Tx가 commit하고 원 receipt 하나로 수렴. 새 Session/출처/archive 없음. 복구 성공 전에 원 PID를 종료하거나 backend 종료를 기다리지 않음 |
| 의미·접근 검증 | 다른 fingerprint는 conflict, 다른 owner의 자기 namespace는 원 receipt를 노출하지 않음. commit 뒤 Book 차단은 복구도 거절. committed NULL mapping은 Integrity로 중단하며 새 접수로 바꾸지 않음 |
| 자원 수명 | UNKNOWN 뒤 scope 재사용 거절. 실패 backend/PID와 fault pool lease 정리·다른 backend 재연결을 확인. 보유한 DB-side socket은 시험이 직접 닫고 cleanup에서도 정리 |

서버 trigger/advisory key는 순서를 고정하는 **시험 장치**다. 업무 trigger/잠금 protocol·production 설정이 아니다.
실제 PostgreSQL SQL·TCP socket과 test wrapper를 사용한 장애 주입이며 실제 배포 proxy·TLS·패킷망의 수용 시험은 아니다.
pgx cleanup이 별도 CancelRequest 연결을 열 수 있으므로 비대칭 장애에서는 그 dial과 이후 Terminate도 명시적으로 차단했다.
그렇지 않으면 backend가 이미 취소된 시험을 “늦게 commit 가능” 증거로 잘못 해석할 수 있다. startup/auth bytes는 해석/저장하지 않는다.

## 복구 경계와 부재의 의미

복구 SQL은 원 `(owner,key)` unique fence → 해당 mapping row FOR UPDATE → Account → Book → 현재 Guard → fingerprint/resource → 원 receipt 순서다.
manifest/evidence/원 pin binding은 저장값에서 읽는다. current provider·새 preparation·next ID·현재 terms 전체를 요구하지 않는다.
원 key가 없어서 임시 mapping을 확보한 경우에도 sentinel 오류로 그 Tx를 rollback한다. 이는 fixture에서 fence를 지난 시점의 receipt 부재일 뿐,
업무 실패/원 요청 rollback 확정이나 자동 재접수 허가·새 public 오류 code가 아니다. 실험은 별도 원 receipt 유지 namespace에 한정된다.

deadline으로 fence를 확정하지 못하면 원 결과는 미해결 UNKNOWN이다. probe의 DB 단위가 중단됐다는 사실과 원 Tx의 결과를 혼동하지 않는다.
probe의 취소/transport 오류에 rollback cleanup 오류가 동반될 수 있다. callback 원 deadline과 ErrRollbackCleanup/observer를 함께 보존·확인하며 이를 자동 retry하지 않는다.
시험의 5초 probe/3초 cleanup은 운영 deadline/retry 정책을 정한 값이 아니다. 같은 Tx callback의 SQL은 같은 goroutine에서 실행하고,
blocker/probe/resolver는 각각 별도 Tx·유한 Context·channel·actual blocking 관측과 cancel/join을 사용한다.

PID/pg_stat_activity 관측은 fixture Oracle와 정리에만 사용한다. production 복구의 선행 조건·pg_terminate_backend API가 아니다.
현재 fixture에는 expiry·root purge/control·실제 namespace 폐기/재사용 writer가 없다. 이 경우의 부재 판별·late write/fence 수명과 전체 writer graph는 별도 gate다.

근거: [ADR-0001](../docs/adr/0001-transaction-bound-capabilities.md),
[PostgreSQL protocol](https://www.postgresql.org/docs/16/protocol-message-formats.html),
[READ COMMITTED](https://www.postgresql.org/docs/16/transaction-iso.html).

## 실행 결과

```text
go test -json -count=1 -timeout=2m ./experiments/importpinorigin
go test -count=1 ./internal/architecture
go build ./cmd/...
go vet ./...
```

수정 후 전체 package test/subtest **54 pass, fail/skip 0**. 선행 42개와 신규 12개 pass event를 포함한다.
architecture·build·vet·gofmt도 통과했다. 로컬 전체 Go suite/race는 새로 실행하지 않았으며 PR 정확 head CI는 따로 확인한다.

첫 실행은 deadline probe에서 예상되는 rollback cleanup 오류를 기존 fixture가 무조건 t.Error로 기록해 실패했다.
해당 probe의 observer로 원 deadline과 cleanup 오류의 동반 보존을 검증하도록 수정했다. 복구 row 잠금도 Guard 전에 확보하도록 리뷰에서 정리한 뒤 재실행했다.
실패 run을 성공으로 집계하거나 단순 retry로 숨기지 않았다. 기존 파일의 gofmt 줄끝 변화는 원 content/baseline hash를 확인해 되돌리고 신규 파일만 format했다.

## 문서 검사

Markdown 281개·상대 링크 1,999개를 검사했다. 변경 문서 10개의 상대 링크 410개·anchor 9개·고정 source path 11개가 유효하다.
fence/공백·허용 변경 13개를 확인했고, 환경/사용자 파일 20개 hash와 다른 저장소의 기존 상태/추적 파일을 보존했다.

## 잔여 수용과 다음 범위

IPS-A06의 retained native fixture에서 실제 COMMIT 미전송/응답 유실·in-flight·취소/복구를 검증했다.
실제 Application/Store/provider·legacy/expiry/deletion control·전체 writer·최소 권한·TLS/proxy·shutdown/운영 장애 수용은 남아 있다.
IPS-A07의 실제 legacy proof/decoder, A08의 실제 Compute exact full terms, A10의 backup/history/설치·복원도 미실행이다.
관계 FK·의미 binding/신뢰 승인·실제 운영 수용을 구분하며 정본 TR-ACC 완료로 승격하지 않는다.

다음 최소 단위는 [구현 순서의 3번](../docs/design/import-pin-support-candidate.md#구현을-나눌-순서) 진입 전,
기존 Selection/command Store/원 receipt에 native provenance를 전달할 작은 값·능력과 격리 연결 수용 범위를 확정하는 것이다.
실제 승인 공급물/target·legacy 근거가 준비됐다고 가정하거나 runtime provider·migration/HTTP를 자동 활성화하지 않는다.
