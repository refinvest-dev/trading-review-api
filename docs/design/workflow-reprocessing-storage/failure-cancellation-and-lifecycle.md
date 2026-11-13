# 재처리 실패·취소·UNKNOWN·ACK·수명

상태: [저장 설계](README.md)의 WUC-08/12와 후속 control 기술 우선안.
[ADR-073 결과 수명](https://github.com/refinvest-dev/context/blob/242777a5a4b5586105a909d0f0b9cd3722e9fdfa/docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md)·ADR-079와 AP05는 계속 미채택이다.
기존 parent CANCELLED와 Analysis의 현재 4상태를 같은 enum으로 합치지 않는다.

## terminal decision과 잔여 정리

| 사건 | 원자 decision/보존 |
|---|---|
| 입력/검증/실행 known failure | parent FAILED·원 failure/lineage·logical active 처리·child 새 실행/공개 차단·cleanup/effect 참조 |
| 명시 사용자 취소가 먼저 | parent CANCELLED·원 cancel key/decision·child 차단/cleanup·logical 관계. 기존 R1/A1 유지 |
| 최종 publication이 먼저 | COMPLETED/공개 결과 유지. 취소는 기존 terminal View이며 결과 rollback/새 generation 없음 |
| 삭제 commit이 먼저 | 해당 scope 새 준비/공개 차단·private 결과를 deletion closure에 포함. 원 요청별 control/generation 보존 |
| ACK 전송 실패 | 이미 공개된 결과/완료 유지·고정 ACK delivery만 재개 |

여기서 R1/A1 보존은 이 작업이 기존 공개 결과를 변경하지 않는다는 뜻이다. 준비 중 다른 정상 작업이 바꾼 latest를 과거 pair로 되돌리지 않는다.
Cancel/FinishFailure는 일반 Run.Update로 terminal 상태만 저장하지 않는다. 현재 Guard/control·원 parent/업무 attempt·child binding·
active execution/외부 send fence·cleanup 소유권을 같은 실제 Tx에서 반영한다. parent terminal이 외부 실제 실행 종료를 의미하지는 않는다.
logical active를 정리하더라도 unresolved create/grant/발행 intent와 재생성 방지 fence를 지우지 않는다. 새 retry 허용은 WP03/child profile 조건이다.
정확 terminal의 반복은 full-binding Existing으로 수렴하고 다른 failure/child로 덮지 않는다. 브라우저 abort는 Cancel Command가 아니다.
malformed/foreign/권한 거절은 terminal business decision을 만들지 않는다. safe code/message·retry 의미는 기존 오류 계약과 채택 profile을 따른다.

## UNKNOWN을 분리한다

| 불명확성 | 원 복구 자료/금지 |
|---|---|
| parent admission/child bind DB commit | 원 public/logical/child intent·권위 fence/receipt. SELECT miss로 새 ID/새 binding 생성 금지 |
| create 응답 유실 | 최초 key/frozen request·고정 child/dispatch/token/input·known job receipt. 새 key/body·receipt 보관 창 밖 무조건 replay 금지 |
| grant update/receipt 저장 | 별도 action key/full body·expected revision/token·next token·최초 effect receipt. expiry가 지났다고 새 action으로 덮지 않음 |
| final publication commit | 원 pair/child/parent/logical success·불변 decision receipt·각 Outbox. 일부 child 조회로 전체 rollback 추정 금지 |
| failure/cancel commit | 원 decision/control·child block/cleanup·logical 관계. 새 retry/취소 intent를 추측 중복 생성하지 않음 |
| purge/checkpoint | 원 resource/incarnation/reservation·actual proof·current claim. 대상/효과 미확인 상태를 absent로 만들지 않음 |

새 connection SELECT 0건이나 이후 503/422/404가 이전 commit/원격 effect 부재 증거는 아니다.
권위 DB/원격 effect를 각 원 identity로 조정하고 설명되지 않는 높은 remote revision도 자동 채택하지 않는다.
grant 최초 receipt는 그 action의 effect이며 최신 status를 과거 PENDING/token으로 되돌리지 않는다.
Normalization/Analytics의 create/replay DTO·attempt/grant precondition·stale 조건은 각 기존 Worker 명세대로 검증한다. 한 generic remote state mapper로 통합하지 않는다.

## private cleanup과 삭제 참여

known abort/취소로 공개되지 않은 child는 모듈 소유 정리 intent/item으로 재개한다. commit UNKNOWN 자원을 orphan으로 즉시 삭제하지 않는다.
정리 reservation은 exact owner/parent/업무 attempt/resource incarnation·shared adoption과 같은 resource guard로 직렬화한다.
Tx 밖 삭제 뒤 actual proof를 현재 claim/control로 checkpoint한다. 이미 진행 중인 write/late create는 DB bool로 종료되지 않는다.
retained source·다른 Run의 canonical/analysis input·다른 owner 자원을 같은 hash/Revision-wide purge로 함께 지우지 않는다.

Book/Account/Session 영향 삭제는 [삭제 저장 설계](../workflow-deletion-storage/README.md)의 count/closure·control·실제 부재 조건에 참여한다.
Raw-only는 retained Ledger/Analysis를 보존한다. reparse의 원 raw 의존과 canonical/retained 분석의 의미를 섞지 않는다.
Normalization 삭제 proof는 원 Run/Session/source generation/request scope 전체를 검증한다. Analytics에는 동등 actual-absence/late-create 계약이 없다.
cancel 202/CANCELLED·TTL·ACK 204·404·lease 만료를 deletion COMPLETED나 외부 자원 부재로 처리하지 않는다.
사용자 취소는 원 raw/공개 source를 삭제하라는 요청이 아니다. cleanup 진행은 정상 ACTIVE read와 별도 control 권위로 재개한다.

## ACK decision과 delivery

prepare/custody receipt는 PERSISTED가 아니다. 요청한 산출물의 최종 공개 Tx에서 각 모듈 disposition/고정 ACK Outbox를 함께 저장하고 commit 뒤 전송한다.
원 ACK ID/key·job/child/payload/attempt/generation·transport/result hash·disposition과 원 decision 시각/body를 재전송 때 유지한다.
전송 성공 직후 종료해도 같은 ACK만 재전송한다. 실패로 재계산/재발행·R1/A1 복귀를 하지 않는다.
나중의 삭제가 기존 PERSISTED를 stale로 바꾸지 않는다. 정당 control ACK를 Root ACTIVE 조건으로 영구 차단하지 않는다.

일반 FAILED/CANCELLED 의도만으로 아직 current인 completed payload에 DISCARDED_STALE를 보내지 않는다.
각 protocol의 실제 삭제/과거 attempt 근거만 사용하고 generation/attempt를 위조하거나 새 disposition을 만들지 않는다.
적합한 ACK가 없는 미공개 결과는 기존 Compute 제한 수명 cleanup을 따른다. 명시 삭제에는 별도 actual absence가 필요하다.
expiry 전 404/409 incident와 pinned expiry 이후 ACK_RESOURCE_EXPIRED 전달 종료는 다르다. 전달 종료는 ACK 수신/전체 purge 성공이 아니다.

## 수명·시계·재시작

| 시계/예산 | 보존할 의미 |
|---|---|
| request/HTTP timeout | API/각 외부 호출 수명. 이미 durable한 parent/child 취소와 다름 |
| parent/child lease | 각 실행 선점 권한·독립 renewal. 업무 attempt/원 cutoff를 연장하지 않음 |
| Compute attempt/cutoff | 각 protocol의 원 생성/attempt pin. 새 Go claim·정상 poll·네트워크 재전송으로 초기화하지 않음 |
| raw/grant/payload/ACK/private resource | 각 원 expiry/보관 정책. 한 TTL이나 Run.createdAt으로 합성하지 않음 |
| parent 전체 준비/발행 판단 budget | ADR-073의 후보이며 수치/reserve·실패 code 미채택. source/child별 창을 임의 24h/무한으로 설정하지 않음 |

R2 대기 중 A2 지연·restart·DB lock/commit UNKNOWN으로 먼저 만료되는 자원이 있을 수 있다.
ADR-073의 제한 창 A/새 custody B는 미채택이며 C(private prepare를 PERSISTED로 취급)/D(무기한 보관 후 공개)로 우회하지 않는다.
채택한다면 cutoff는 lock 뒤 **공개 승인 판단**의 한계이지 commit/ACK가 반드시 만료 전에 끝난다는 보장이 아니다.
reserve 소진을 실제 payload 만료 code로 위장하거나 이번 문서에서 새 deadline/오류를 도입하지 않는다.

재개는 원 immutable intent/phase/receipt·현재 claim에서 시작한다. 정상 Pending은 dependency 실패가 아니고 claim/poll/HTTP retry·업무 실패 counter도 구분한다.
준비 완료 child의 계산을 parent lease 재선점 때문에 다시 하지 않는다. unresolved 효과·원 시작 시각/누적 budget을 release/reset으로 지우지 않는다.
종료는 새 claim 중단→유한 I/O/heartbeat 정리·join→pool Close다. join 실패·Go lease 반환은 외부 Compute 실제 부재 증거가 아니다.
private 저장/권위·최종 graph·결과 수명·Analytics absence·운영 증거가 확보되기 전 복합 runtime 지원 완료로 표시하지 않는다.
