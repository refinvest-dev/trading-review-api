# AW09~11 — ACK·정리·종료

상태: [Worker 명세](README.md)의 후보. 정상 실행 권위와 lifecycle/control 권한은 다르며 Root ACTIVE를 모든 후속 단계에 요구하지 않는다.
삭제 scope 권위는 Record, 전체 조율은 Workflow, Analysis는 자기 실행/결과/ACK/cleanup checkpoint를 소유한다.

후속(2026-12-25): 분석의 ACK와 발행 결과 삭제는 [D14](result-publication-and-ack.md#d14-6-ack)가 정리했다.

## AW09 commit 이후 ACK

1. 일반/최종 Workflow publication 또는 승인된 stale 폐기 결정과 같은 Tx에 고정 ACK Outbox를 저장한다.
2. queue-only claim Tx를 끝낸 뒤 현재 outbox/control 권위·원 decision receipt/nonce를 검증한다.
3. DB Tx 밖에서 원 ACK key/body를 전송한다. ackId·job/Run/payload/transport SHA·terminal result hash·attempt/generation·disposition은 고정이다.
4. 새 Tx에서 원 item/current claim과 receipt를 비교해 delivery 결과·nextDue/안전한 incident를 기록한다.

| 응답/장애 | 저장 결과 |
|---|---|
| 204·동일 ACK replay 성공 | 원 delivery 완료. 응답 직후 crash면 같은 ACK를 재전송 가능 |
| timeout/응답 유실·receipt 저장 UNKNOWN | 같은 ACK/key/body로 조정. 결과 재발행·새 Run·다른 disposition 금지 |
| 원 pinned expiresAt 뒤 404/410 | 정본 조건을 확인해 ACK_RESOURCE_EXPIRED로 item 종료. 원 publication/disposition은 유지 |
| expiry 전 404 또는 409 | incident/권위 조회. 무조건 성공·새 key·PERSISTED↔DISCARDED_STALE 전환 금지 |

DISCARDED_STALE은 정확 job/Run descriptor와 old attempt 또는 증가한 deletion generation proof를 요구한다.
각 staleReason과 currentAttemptToken/currentDeletionGeneration을 고정하고 Normalization ACK body를 Analytics에 그대로 보내지 않는다.
local FAILED·취소·기한 소진만으로 새 stale 사유를 만들지 않는다. FAILED/CANCELLED Compute job에는 ACK할 완료 payload가 없다.
ACK 전달 전 Book 삭제가 발생해도 이미 commit된 PERSISTED decision을 바꾸지 않는다. 정상 read guard가 닫혔다는 이유로
정당한 outbox/control을 영원히 멈추지 않는다. ACK expiry 종료는 전체 Compute 실행 자원 부재 proof도 아니다.

## AW10 취소·실제 부재·cleanup

Go 삭제/실행 차단의 current Guard/control·정확 scope/generation/request를 먼저 저장하고 Compute cancellation을 best effort로 보낸다.
cancel key·원 job/Run/source·전송 intent를 보존하며 응답 유실 시 같은 요청으로 복구한다.
202 응답도 상태를 확인해야 한다. 이미 COMPLETED인 job을 포함할 수 있고 이것만으로 취소·정리 완료를 선언하지 않는다.
Go local terminal·lease 만료·Compute 404/TTL 하나를 모든 실행/저장 자원의 부재로 바꾸지 않는다.

| component | 확인/미확인 checkpoint |
|---|---|
| Go execution/stream | 해당 task/heartbeat/reader·spool writer 종료와 join·현재 intent/nonce |
| DB result/stage/read index | 정확 scope/Run/result·private/public stage·read model의 실제 purge·현재 deletion request binding |
| input Artifact/adoption/grant/key | shared 참조/active workspace·다른 Run 채택 보존·정당한 폐기 및 부재 |
| Compute job/grant/input/payload/runtime | Analytics에 유효한 원격 취소/부재 계약·권위 증거. 불명확하면 미확인 |
| checkpoint 완료 | 원 deletion request/scope/generation·current claim/version 아래 실제 검증한 component만 완료 |

현재 [runtime 삭제 정본](https://github.com/refinvest-dev/context/blob/d6eb79cb7b4308b21e2787c3387955476f29a78c/docs/TRADING_RUNTIME_DELETION.md)은 **Normalization 전용**이다.
Run ID 기반 create fence·source generation 분리·실행 자원 실제 종료/ABSENT를 Analytics에 이미 제공하는 계약으로 해석하지 않는다.
특히 job ID를 모르는 create UNKNOWN 중 삭제와 늦은 create의 재생성 차단·Analytics 실행 자원 부재 증거가 후속 Context/Compute gate다.
Go는 새 실행/공개를 즉시 차단하고 원 intent를 보존해 재조정하지만, 빈 job 목록/404·cancel 접수만으로 전체 삭제 COMPLETED를 표시할 수 없다.
새 Analytics deletion endpoint·Normalization receipt의 재라벨·임의 runtime table 접근으로 이 공백을 메우지 않는다.

후속(2026-12-24): 이 공백은 Context ADR-105 C2의 Analytics 삭제 operation과 Compute 구현으로 닫혔고, Go 삭제 Worker의 호출·`ABSENT` 확인은
[U4](../../../engineering/ANALYSIS_RUNTIME_DELETION_VERIFICATION.md)가 격리 구현했다. 결과가 생긴 뒤의 삭제는 아직 열려 있다.

Raw-only는 기존 Ledger/Analysis를 보존하며 현재 raw generation과 immutable source generation을 같은 카운터로 취급하지 않는다.
Book/Session 삭제의 target closure는 Record의 request-time checklist를 따르고 임의로 모든 Book 범위에 확대하지 않는다.
미채택/실패 spool은 원 자원/intent·stage incarnation·shared adoption을 확인한 durable cleanup으로 처리한다.
정본의 orphan spool 최대 PT24H sweep을 지키되 active/private staging을 orphan으로 오인하거나 restart로 수명을 새로 시작하지 않는다.
active staging의 최종 판단 창·cleanup 예산과 원격 absence 계약은 별도 gate이며 미확인은 접근 차단을 유지한 채 복구한다.

## AW11 Go host drain·join·재시작

```text
신규 tick/claim 중단
 -> 진행 중 단계의 유한 drain (외부 응답/영속 decision 정리)
 -> 강제 취소·Body/file Close·heartbeat/작업 goroutine join
 -> 후속 저장/cleanup 책임과 원 UNKNOWN intent 확인
 -> DB pool/공유 transport 등 자원 종료
```

작업 ctx는 process lifecycle에서 만들고 각 DB/HTTP/파일 단계에 유한 operation budget을 적용한다.
브라우저 ctx·만료한 사용자 위임 token을 장기 실행 권위로 저장하지 않는다. 제한된 cleanup ctx는 취소된 원 ctx와 분리하되 무기한 Background 작업이 아니다.
renew를 구현할 경우 원 nonce/version·현재 parent/operation 권위·만료 전 CAS와 별도 heartbeat 종료/join을 설계한다.
ctx 취소·lease 갱신 중단만으로 task가 끝났다고 보지 않는다. old Worker 결과는 새 claim CAS를 통과할 수 없어야 한다.

기존 [Go 종료 규칙](../../architecture/16-runtime-foundation.md)처럼 미join task가 쓰는 pool을 먼저 닫지 않는다.
현재 ErrUndrained는 HTTP handler 종료 경계이며 향후 Worker에 같은 자원 순서/실패 의미를 적용할 구체 host/binding은 미구현이다.
Python host의 daemon heartbeat·1초 join timeout을 Go 완료 증거로 복사하지 않는다. 미join은 안전한 process 종료/영속 재개 경계로 다룬다.
claim 재개는 새 nonce와 원 intent/checkpoint를 사용하고 Go shutdown이 Compute job retry 또는 새 attempt token을 자동 발생시키지 않는다.

동시 실행은 phase별 bounded pool·DB/HTTP/file/spool quota로 조립한다. batch Limit을 같은 수의 goroutine 생성 명령으로 해석하지 않는다.
callback 내 비동기 DB 작업·tick 뒤 숨은 goroutine·범용 BaseWorker/모든 오류의 전체 Use Case replay는 피한다.
관측은 phase·safe code·실패 종류/시간·현재 claim 결과 등 제한된 label을 사용한다. Run/job correlation은 허용 범위에 두고
owner/account·locator/token·raw row·원 driver 오류·private full hash는 로그/trace/metric label에 넣지 않는다.
업무 ready 활성화는 실제 binding·미채택 정책/권위·remote absence·저장/동시성/운영 gate를 확인한 뒤다. 현재 standby/ready 503은 바꾸지 않는다.
