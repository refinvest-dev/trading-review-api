# AW04~06 — Poll·grant update·retry·terminal

상태: [Worker 명세](README.md)의 후보. 숫자/enum은 기존 ANALYTICS_RETRY_V1·정본 protocol에 한정한다.
Normalization grant action·일반 Backtest timeout·미채택 Analytics hard deadline을 가져오지 않는다.

후속(2026-12-25): [D13](poll-grant-and-retry.md)이 이 후보를 대체한다. 특히 갱신 key/body는 저장하지 않고 다음 status로 확인한다.

## AW04 status 관측과 저장

1. due poll 항목을 claim/commit하고 새 scope에서 current parent/data Guard·Run/job/claim binding을 확인한다.
2. DB Tx 밖에서 GET status를 호출한다. owner JWT 만료/브라우저 poll이 Worker 실행의 clock이 되지 않는다.
3. job/logical/Run/kind·attempt/token/generation·input hash/spec·Config hash·전체 VersionSet·retry/delivery policy와 cutoff를 대조한다.
4. 새 Tx에서 원 관측 identity와 현재 claim/Run version을 비교해 status/nextDue·safe failure/terminal 관측을 반영한다.

상태 응답을 current로 인정하기 전 원 pending grant intent/receipt와의 관계를 복구한다.
Compute status에 Go claim version이 없으므로 지연된 응답의 저장은 Go CAS와 단일 진행 중 intent를 통해 fence한다.
이미 더 높은 attempt/revision이나 terminal을 저장했다면 오래된 응답으로 되돌리지 않는다. 모르는 더 높은 revision도 정당한 진행으로 무조건 채택하지 않는다.
정상 PENDING/RUNNING poll은 실패 counter를 소모하지 않는다. DB/HTTP 장애·invalid identity는 별도 실패/운영 이상이다.
조회 404를 Go 접수 부재·작업 실패·취소 완료로 즉시 바꾸지 않는다. 원 job/receipt·terminal/expiry/cleanup 관측으로 분류한다.
Compute status GET이 retry cutoff expiry를 반영할 수 있어도 Go public GET이 그 HTTP를 대신 호출하지 않는다.

## AW05 grant action 선택

| mode | 필요한 원격 사실 | token/attempt/revision |
|---|---|---|
| REPLACE_QUEUED_GRANTS | PENDING·active claim 없음·현재 attempt의 committed failure 없음·두 fresh unconsumed grants | nextAttemptToken은 현재 token과 같음·attempt 유지·grantRevision+1 |
| START_RETRY_ATTEMPT | committed retryable failure·retryAvailable·남은 attempt/cutoff·active claim 없음 | 별도 고정 nextAttemptToken·attempt+1·grantRevision+1 |

claim 전 queued expiry와 claim 뒤 fetch 실패를 같은 상태로 취급하지 않는다.
Compute worker lease 재선점은 committed failure가 없을 때 같은 attempt이며, Go가 lease 만료만 보고 START_RETRY_ATTEMPT를 보내지 않는다.
필수 판단 자료가 없으면 status를 다시 확인하고 remote CAS가 최종 경합을 판단한다. PENDING 하나만 보고 mode를 선택하지 않는다.

각 update는 create/public key와 다른 key를 가진다. 다음 전체 body를 안전한 durable intent에 고정한다.

```text
job + mode + expectedGrantRevision + expectedAttemptToken
+ expectedInputHash + versionSetHash + deletionGeneration + expectedRetryCutoffAt
+ nextAttemptToken + 두 Artifact stable fields/locator/expiry
```

원 cutoff는 status가 반환한 정확 값이며 fresh now+24h로 바꾸지 않는다. full-body fingerprint에는 locator/expiry도 포함된다.
외부 grant 발급/준비는 DB Tx 밖에서 하고, parent/Guard·current claim·expected remote identity를 재확인한 짧은 Tx에서 intent를 저장한 뒤 전송한다.
한 job의 unresolved update intent를 둔 채 두 번째 update key/body를 생성하지 않는 보수적 우선안이다.
generation·input/config/version·원 Artifact semantic pin은 grant update에서 바뀌지 않는다.

## 최초 receipt와 UNKNOWN 복구

| 결과 | 처리 |
|---|---|
| 정상 update receipt | 원 key/body/job/mode와 expected→result revision/token/attempt를 대조해 effect receipt로 저장 |
| 같은 key/body replay | 최초 receipt가 돌아올 수 있음. 그것은 최신 job status가 아니며 원격/로컬 최신 attempt를 PENDING으로 되돌리지 않음 |
| timeout/Go receipt commit UNKNOWN | 원 key/body/expiry/next token 그대로 복구. lease 교체나 현재 시간이 바뀌어도 새 body로 같은 key를 보내지 않음 |
| 409 stale expected 값/claim 경쟁 | code/원 intent·current status를 확인해 superseded/미적용/효과 불명확을 구분. 무조건 token/revision 증가·즉시 loop 금지 |
| 원 grant가 만료된 UNKNOWN | expired locator를 fresh 값으로 바꿔 같은 update key 재사용 금지. 우선 원 receipt/권위 상태로 효과 해소 |

effect receipt를 기록하는 것과 현재 job 상태를 갱신하는 것은 다르다. 과거 receipt를 늦게 받았어도
원 action 해소 사실만 반영하고 최신 status는 별도 검증한다. status revision 증가만으로 원 update의 exact 효과가 증명됐다고 하지 않는다.
권위 있는 해소가 안 되면 unresolved로 남기며 새 intent·새 key·다른 nextAttemptToken으로 충돌을 숨기지 않는다.

## AW06 retry budget과 terminal

Compute는 최초 포함 최대 3 attempt·job 생성부터 24h를 강제한다. committed retryable failure는 PENDING+lastAttemptFailure+retryAvailable로 남고
Go Run은 retry 가능 동안 RUNNING이다. 실제 retry는 Go가 START_RETRY_ATTEMPT를 보낸다. nonretryable 또는 소진은 Compute FAILED다.
503 pre-admission retry·Go lease 재선점·정상 poll·다운로드 재시도·ACK 전송을 Compute attempt 수에 더하지 않는다.
현재 attempt 실패가 worker 시작 전 발생해도 정본에 따라 attempt가 소비될 수 있다.
backoff 목록에 4s가 있다고 네 번째 계산 attempt를 허용하지 않는다. 세 번째 실패/소진에서는 신규 attempt를 시작하지 않는다.

정본 backoff 1s/2s/4s·jitter≤250ms와 cutoff/grant expiry를 함께 적용한다. 정확 attempt/action·원 retry anchor·nextDue·실패 횟수는 durable 저장한다.
restart/새 stage/정상 poll이 이전 실패 예산을 초기화하거나 cutoff를 연장하지 않는다.
Go preparation·job 생성 전 전송·status/download/ACK/cleanup의 별도 budget 수치는 물리/운영 gate다.
UNKNOWN·cleanup 오류·취소/소진이 있으면 retryable=true 한 필드로 단계 전체를 반복하지 않는다.

Compute FAILED의 승인된 safe code는 원 Run 실패/incident로 처리하고 기존 published result/pointer는 유지한다.
Metric의 unavailable/sample/capability/zero Findings는 job failure가 아니며 정상 completed payload를 검증한다.
Compute CANCELLED는 알려진 lifecycle intent와 연결해 차단/cleanup을 진행하되 접근 가능한 public Run projection은 AP05 gate다.
unexpected CANCELLED를 새 public enum이나 임의 FAILED로 정규화하지 않는다. local terminal failure만으로 원격 자원 부재/새 stale ACK를 증명하지 않는다.
