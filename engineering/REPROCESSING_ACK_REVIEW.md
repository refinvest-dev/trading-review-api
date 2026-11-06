# 재처리 ACK·결과 수명 검토

상태: context ADR-073 초안을 위한 구현 대조 기록. **G04는 아직 열려 있다.**
정본 초안은 context `docs/TRADING_REPROCESSING_RESULT_LIFECYCLE_DRAFT.md`이며 확정 계약이 아니다.
이 문서는 wire/state/TTL을 변경하지 않고 코드에서 관측한 동작과 검증할 사항을 기록한다.

## 근거 revision

- Compute: `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`
- Core: `272b6b90bb1136ad598ab8eb8f70ec8aa6228c6b`
- 실제 DB·HTTP 검증이 아닌 소스 조사다. 후속 runtime drift는 인계 시 재조사한다.

## 관측 동작

| 구현 | 확인한 내용 | 설계에서의 해석 |
|---|---|---|
| Compute `application/terminal_delivery.py` | 404/409 등 feature별 ACK 오류 mapping | 일반 404를 성공·실제 부재로 해석 금지 |
| Compute `persistence/postgres/trading_analytics_jobs.py:acknowledge` | body 전체 fingerprint, 기존 receipt replay 후 유효 payload 확인 | timestamp도 재전송에서 고정, 신규 ACK는 expiresAt 이후 거절 |
| Compute `persistence/postgres/trading_review_jobs.py:acknowledge` | key/fingerprint replay, job/payload identity 확인, 신규 ACK query에 expires_at predicate 없음 | cleanup 전 늦은 ACK 수락 여지를 계약 보장으로 사용하지 않음 |
| Core `TradingNormalizationAcknowledgementService.kt` | ACK budget은 payload expiry와 retry policy 한계로 제한, 실패 시 outbox terminal failure | ACK 전송 실패가 이미 발행된 Revision을 되돌리지 않는 방향과 일치 |

Normalization과 Analytics의 구현 차이를 임의로 통일하는 코드 변경은 이번 단계에서 하지 않는다.
현행 contract의 TTL을 보수적으로 적용하고 두 경로의 실 HTTP/DB 경계 테스트를 준비한다.

## 제안의 적용 경계

초안 A는 private prepare 상태의 조기 PERSISTED를 금지하고 만료 전 발행 판단을 제한한다.
reserve는 commit/ACK 전달 보장이 아니다. final decision 뒤 장애·만료 시에도 commit 결과를 확인하고
ACK transport 상태를 분리해야 한다. 실제 적용 수치와 safe failure code는 승인 전 생성하지 않는다.
child Run/Session·latest pointer는 G03, Tx/잠금 실험은 G01/G02의 선행 gate다.

초안 B를 택하면 새 custody receipt와 version/retention/privacy/cleanup 설계가 필요하다.
기존 PERSISTED를 비공개 저장 의미로 확대하거나 현재 orphan 상한을 묵시적으로 늘리지 않는다.

## 후속 검증

- RACK-DRAFT-01~12를 승인 후 확정 Acceptance ID에 연결한다.
- ACK 재전송의 body·timestamp·attempt·generation 불변성을 검증한다.
- R2/A2 지연·cutoff 도달·lock wait·commit 응답 유실·receipt 만료·취소/삭제 경합을 주입한다.
- worker crash와 orphan 사본 정리를 기존 최대 보관·암호화·backup 정책 아래 검증한다.
- 현재까지는 정적 문서/코드 검토이며 Go/Compute runtime E2E를 실행하지 않았다.
