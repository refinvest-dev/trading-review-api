# Import pin Origin/archive SQL 격리 검증

기준일: 2026-11-22(착수: 2026-11-21). Go main `b3006c7917c8fdb7c237297129a47b0b23c387c2`(#105), Context `61f29035bbb1547af0be4a6d98a1f99f600d4828` 기준이다.
착수 시 #102는 미병합이었다. [물리 저장/Tx 후보](../docs/design/import-pin-physical-storage.md)와 [구현 순서](../docs/design/import-pin-support-candidate.md)의 2번 일부를
[experiments/importpinorigin](../experiments/importpinorigin/README.md)에 test-only로 구현했다. production migration/Store/공개 capability를 추가하지 않았다.

## 실제 환경과 실행

로컬 Go 1.27.3/Windows·CGO disabled, PostgreSQL 16.4의 loopback `refinvest_integration`에서 실행했다.
DB 값은 기존 integration 로컬 환경을 메모리로 읽어 전달했다. URL/credential·개별 업무 row를 로그/문서에 기록하지 않았다.
필수 DB flag·실제 DB identity/host 검증과 고유 `tr_tx_` schema의 생성/정리, 동일 Runner/Scope·두 pool을 사용했다.
READ COMMITTED를 실제 SHOW로 확인했으며 namespace/adoption/GC의 blocking edge는 pg_blocking_pids로 관측했다.
public/Core/Compute 업무 테이블·기존 migration/history·사용자 설정/서비스를 변경하지 않았다.

```text
go test -json -count=1 -timeout=2m ./experiments/importpinorigin
go test -count=1 ./internal/architecture
go build ./cmd/...
go vet ./...
```

최종 test/subtest pass event **42개, fail/skip 0**. 처음 41개 통과 뒤 conflict-to-lock GC gap을 추가해 최종 재검증했다.
format·architecture·build·vet도 통과했다. 로컬 전체 Go/PostgreSQL suite나 race를 새로 실행하지 않았으며 PR의 정확 head Linux CI는 별도 확인한다.
generic fixture는 real Domain/인증·Snowflake·full lifecycle을 대체하지 않는다. 아래 성공 표시는 **관측한 fixture 범위**다.

## 문서 검사

Markdown 280개·상대 링크 1,984개를 검사했다. 변경 문서 9개의 상대 링크 395개·anchor 8개·고정 source path 9개가 유효하다.
fence·공백·허용 변경 범위 16개와 기존 환경/사용자 파일 20개 hash, 다른 저장소의 기존 상태/추적 파일 보존도 확인했다.
관계 DDL·검증 단계·callback 배치를 읽기 좋게 정리한 뒤 해당 PostgreSQL 실험을 다시 실행해 42 pass·fail/skip 0을 확인했다.

## 관측 결과

| 검증 | 실제 결과 |
|---|---|
| native 양방향/owner/self FK | 원 출처 없는 commit·잘못된 자기 ID/owner·중복 Origin 거절. 지연 FK는 callback 성공 뒤 commit에서 실패함을 관측 |
| same Tx 저장 | Session/Origin/원 mapping·처음 생성한 archive의 txid 관측 일치. 결과는 Runner commit 성공 뒤 반환 |
| 중간/commit 실패 | namespace/artifact/Session/Origin/Complete/commit 전 6곳의 callback 오류와 Complete 후 역참조 위반에서 신규 행 전부 rollback·zero result |
| 원문·무결성 | 원 fixture/CRLF BYTEA와 octet count 보존·Go/DB SHA 일치. DB 256 KiB 정확/초과·잘못된 count/hash·불변성 trigger/참조 삭제 거절 |
| role 예산/binding | evidence 64 KiB 경계 저장·초과 거절. profile/policy/원 pin/terms ID·role 교환을 거절. 이는 전체 V1 Schema/승인 검증이 아님 |
| nullable / generic FK 한계 | unmarked 신규 INSERT가 commit 가능하며 NULL만으로 legacy 판정 불가. 잘못된 profile 직접 SQL은 FK만으로 막히지 않고 읽기 metadata 검증이 거절 |
| 승자/현재 provider | 동일 key 후발 Tx의 실제 대기를 관측. nil provider/불일치 candidate라도 원 승자 receipt 유지, 다른 fingerprint는 conflict |
| 다른 owner / 재사용 rollback | owner별 원 binding은 분리하면서 공개 합성 archive 3개 공유. 한 소유자의 실패가 다른 소유자의 committed row를 삭제/교체하지 않음 |
| GC 양방향 | adoption이 먼저면 GC는 대기 후 새 문장으로 참조를 재확인. GC가 먼저 삭제하면 후발 adoption이 같은 원 bytes를 다시 저장 |
| conflict-to-lock gap | DO NOTHING 직후 잠금 전에는 NOWAIT GC가 승리함을 강제로 관측. 행 부재를 성공/손상으로 단정하지 않고 rollback한 뒤 명시적 새 DB 시도로 수렴 |
| raw/full fixture purge | raw-only flag 뒤 원 receipt 유지. Origin→Session 순 삭제·fixture Book block 뒤 late admission 거절. 다른 owner 참조가 남은 archive는 GC하지 않음 |
| Tx capability / 미완료 mapping | nil/종료 Scope의 pool fallback 거절. committed NULL mapping을 새 접수 권한으로 사용하지 않음 |

native archive SHA CHECK는 PostgreSQL 내장 함수로 검증했으며 extension 설치는 하지 않았다.
손상 저장 부정 test의 CHECK 제거는 새로 생성한 자기 fixture schema에만 적용했다. 실제 데이터/제약을 제거하거나 hash collision을 만들어낸 것은 아니다.
기존 실제 legacy 행이나 native 표시를 backfill하지 않았다.

## IPS-A 수용 범위

각 행은 정본 TR-ACC나 운영 수용 완료가 아니다. 원 IPS의 전체 조건과 fixture 성공을 구분한다.

| ID | 이번 상태 | 남은 범위 |
|---|---|---|
| A01 | fixture FK/owner/self/중복/누락·NULL 보존 검증 | 실제 설치/upgrade·모든 신규 writer 필수 표시·권한/제약 인계 |
| A02 | 단일 synthetic profile의 원 pin/policy·참조/역할 binding 일부 검증 | 전체 Schema/복수 profile·trusted evidence/실제 source·business reader 통합 |
| A03 | bytes/count/native SHA·충돌 재대조·불변성·파일 경계 일부 검증 | 실제 payload/aggregate 예산·저장 읽기/heap·production adapter와 권한 |
| A04 | checkpoint/지연 FK commit 실패·같은 Tx·commit 뒤 결과의 fixture 검증 | 실제 Application/Store/public ingress·모든 writer/장애 수용 |
| A05 | same key/현재 candidate 부재에도 원 native receipt 유지 일부 검증 | 실제 authority/Guard·legacy reader·정책/retired decoder 연결 |
| A06 | 초기 실험에서는 미실행. 후속 [UNKNOWN 격리 검증](IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)에서 retained native fixture의 실제 transport/원 fence 복구 성공 | 실제 Store/namespace 수명·삭제/legacy·TLS/proxy/운영 장애 수용 |
| A07 | NULL/직접 writer negative control만 실행 | 실제 target/producer·행별 legacy proof·미지원/손상/복원 reader |
| A08 | terms 식별/원 version map 참조의 fixture 대조만 실행 | 실제 전체 catalog·descriptor/Compute exact 소비·중복/지원 수용 |
| A09 | raw/full fixture block/purge·shared adoption/GC SQL 일부 검증 | 실제 Generation/Tombstone·control/closure·Object/key/grant 부재·전체 lock graph |
| A10 | backup/history/설치·복원 **미실행** | target·migration authority·backup restore/tombstone 재적용·실제 upgrade 리허설 |

이 초기 기록의 다음 단위였던 A06은 후속 [원 namespace UNKNOWN 복구](IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)에서 fixture 범위로 검증했다. 초기 42 pass를 후속 54 pass와 혼합하지 않는다.
복원/설치·실제 계약/Port/Store/provider 연결은 남은 표의 gate와 함께 별도 범위로 진행한다. 이 실험을 전체 Origin SQL 수용·배포 승인으로 확대하지 않는다.
