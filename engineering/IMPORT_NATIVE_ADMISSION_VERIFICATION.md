# Native Import Create·Store·원 receipt 격리 검증

기준일: 2026-11-22. Go main `490a61f2edf9991e4dc78e7ad5a1508fc579153b`(#109 병합), Context `61f29035bbb1547af0be4a6d98a1f99f600d4828` 기준이다.
[소비자 계약](../docs/design/import-pin-consumer-contract.md)의 2번을 [32번](../docs/architecture/32-import-native-admission.md)에 따라 기존 in-process Create에 연결했다.
실제 승인 provider·설치 migration/legacy·HTTP/운영 연결과 구분한다. 후속 [조립 경계 리팩터링](COMPOSITION_REFACTOR_VERIFICATION.md)에서 root 진입점을 유지하며 private 조립/오류 시험을 internal/composition으로 이동했다. 아래 수치·module 시험 위치는 최초 Native 구현 당시 기록이다.

## 구현과 데이터 경계

- Application의 준비 함수를 PreparedSelection으로 바꾸고 준비 실패의 단일 bounded replay-only 경로를 연결했다.
- command Store가 Session/native marker·Origin·세 archive·원 idempotency mapping을 동일 실제 Tx에 저장한다. Complete는 현재 Guard/저장 binding을 다시 확인한다.
- receipt는 PinnedValues/NativeOrigin과 bounded 역사 metadata만 반환한다. actual terms payload·current provider는 읽지 않는다.
- 공개 조립 profile에 primitive Origin/원 archive, options에 필수 probe timeout을 추가했다. 기존 callback 소비자는 새 입력을 제공해야 한다.
- 기존 metadata codec의 selected binding 로직을 공유하고 Native receipt decoder를 분리했다. 원 pin JSON/hash/fingerprint·공개 Command/Result는 유지한다.

test fixture는 versioned synthetic 공급 artifact에서 자체 profile/참조를 만든다. 테스트를 Native 계약에 맞춘 것이며 실제 stored row backfill/legacy 승인/실제 catalog 승격이 아니다.
고유 disposable schema에 marker/FK·immutable archive/Origin·관측용 txid를 추가했다. txid는 시험용이며 production column 제안이 아니다.
공통 idempotency table에 Import 전용 resource FK를 설치하지 않았다. 전체 Session writer/DDL/privilege 수용은 후속이다.

## 실제 실행

Go 1.27.3/Windows, CGO disabled, 필수 DB guard를 사용했다. DB는 loopback `refinvest_integration`만 허용하며 test별 고유 schema를 정리한다.
target DB/production data·환경 파일은 변경하지 않았다.

```text
go test -json -count=1 -timeout=3m ./internal/modules/tradingrecord/...
go test -count=1 ./internal/architecture
go build ./cmd/...
go vet ./...
```

최종 **716 test/subtest pass, fail/실제 test skip 0**. `[no test files]`의 package skip 9개와 실제 test skip을 구분했다.
Import PostgreSQL 66, pin Adapter 51, pinidentity 110, pin Port 16, Application Import 16, module 오류 경계 9개를 포함한다.
architecture·build·전체 vet·변경 Go format도 통과했다. 로컬 race/전체 Go suite는 새로 실행하지 않았으며 정확 PR head CI는 별도다.

첫 보강 실행에서 두 Guard fixture가 DELETION_PENDING과 generation 0을 조합해 Integrity로 거절됐다. 유효한 generation 1로 고쳤다.
뒤 보강 테스트의 typed Book ID 컴파일 오류도 수정했다. 실패한 실행을 성공 집계하지 않고 위 최종 전체 회귀 결과를 사용한다.

## 실제로 관측한 성질

| 범위 | 관측 |
|---|---|
| 같은 Tx | Session·Origin·archive·원 mapping의 관측 txid 일치, 세 archive의 원 bytes/byte_count 보존 |
| rollback | archive/Session/Origin insert 실패·Complete 실패·지연 FK commit 실패에서 모든 신규 행 0건/zero Result |
| 공유/충돌 | 실패한 두 번째 binding이 committed archive를 보존. 같은 SHA의 손상 bytes는 overwrite/adopt하지 않음 |
| inserted binding | Domain/준비 policy 불일치, Complete 전 입력 변경/Origin 제거·현재 parent 차단을 거절하고 전체 rollback |
| 원 receipt | 현재 provider 미호출, actual terms payload를 격리 fixture에서 손상시켜도 원 receipt 유지. history metadata/Origin은 필수 |
| legacy 구분 | NULL native marker/Origin 부재를 legacy/new 승인으로 바꾸지 않고 Integrity. repin/새 ID/원 row 재작성 없음 |
| 준비 실패 miss | provider/binding/ID/잘못된 ID 실패의 원 안전한 오류 유지. 신규 Session/Origin/archive/잠정 mapping 0건, 준비 재호출 없음 |
| advisory miss 경합 | provider/검증/ID 단계에서 다른 요청을 commit시킨 뒤 실패시켜 원 fence의 승자 복구. 별도 goroutine의 제출 순서 대신 commit checkpoint로 interleaving 고정 |
| 오류 우선 | 승자의 현재 Guard·fingerprint conflict·저장 receipt 손상이 준비 오류보다 우선. 요청 취소 유지, 비공개 diagnostic 미노출 |
| 실제 대기 예산 | 별도 Tx가 원 namespace를 보유, pg_blocking_pids로 probe의 실제 wait edge 확인. 두 번째 Tx의 유한 deadline으로 종료, 새 admission/provider/ID retry 없음 |
| 내부 control | exact clean miss만 내부 전달. joined cleanup/UNKNOWN·취소/deadline을 miss fallback으로 덮지 않음. 최외곽에서 sentinel 노출 금지 |
| UNKNOWN 출처 | provider/ID/authority 의존성 UNKNOWN은 Import admission UNKNOWN으로 표시하지 않음. 실제 business Runner UNKNOWN은 기존 안전한 경계 유지 |
| 기존 회귀 | same-key 동시 생성·다른 Book conflict·현재 parent 잠금/차단·raw-only·terminal 상태 원 replay·fingerprint/원 namespace 검사 유지 |

기존 Create의 응답 유실 검사는 commit 후 OutcomeUnknown을 주는 **제어 hook**이다. 이번 Native Create에서 실제 TCP 응답 유실을 새로 재현하지 않았다.
[선행 UNKNOWN 실험](IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)의 실제 transport 검증을 이번 전체 Create의 실행 증거로 합산하지 않는다.
대기 timeout 때 Runner의 cleanup 관측/원인을 보존하는 경로도 검사하며 cleanup 실패를 miss로 돌리지 않는다.

## IPC 수용 범위와 남은 조건

| IPC | 이번 범위 | 남은 조건 |
|---|---|---|
| A01~A03 | 준비/receipt 값·기존 복사/원문·선택 binding/identity 회귀·계층 검사 | 실제 전체 공급 Schema·release/trust/Compute 지원 |
| A04~A06 | 실제 Store의 동일 Tx/지연 commit rollback·prepared 대조·Complete 원 binding/parent | 전체 writer/권한·모든 불변 필드/물리 관계/운영 설치 |
| A07~A09 | Native 원 receipt·최종 승자·provider/검증/ID 실패 interleaving·fenced miss rollback | 실사용 namespace 수명/삭제 control·환경별 장애 |
| A10~A11 | 실제 fence wait/deadline·취소·정확 miss/cleanup/UNKNOWN 우선·오류 안전성 | 전체 Native Create의 실제 TCP commit 유실·in-flight recovery/복원 수용 |
| A12 | Native marker/Origin 필수·unknown/unsupported fail closed | 실제 legacy inventory/proof/형식별 reader. NULL은 proof 아님 |
| A13~A14 | 기존 current Guard/foreign/raw-only/namespace/fingerprint·public C/Q/Result 회귀 | 실제 authority/HTTP/Core consumer·모든 writer/삭제·운영 handover |

소비자 계약 2번의 명시 격리 구현을 완료했다. IPC-A 전체·실서비스 준비 완료를 선언하지 않는다.
실제 provider의 전체 payload Schema/신뢰·release 근거, target DB history/migration·ID/최소 권한·backup restore·Core 단일 writer 인계는 실행하지 않았다.
실제 HTTP/JWT/Gateway·Compute/Storage·Worker/E2E·full 삭제/GC/shared adoption 수명·부하/heap 수용도 미실행이다.
다음 단위는 실제 provider의 전체 Schema/trust 구현 범위와 공급 근거를 확인하는 것이다. 실제 artifact가 없으면 synthetic fixture로 운영 승인하지 않는다.

## 문서·변경 범위 보존

Markdown 288개·상대 링크 2,098개, 변경 문서의 상대 링크 485개·anchor 10개·고정 source path 11개/source anchor 1개를 검사했다.
허용 변경 31개(Go 20/문서 11)·fence/공백·기존 Context oracle/공급 artifact 보존을 확인했다.
환경/사용자 파일 20개의 hash와 다른 다섯 저장소의 HEAD/branch·기존 수정/untracked·추적 파일을 보존했다.
