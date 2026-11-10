# Stage·Publication·ACK의 저장 메서드와 CAS

상태: [상세 계약 후보](README.md)의 P10~P14. 기존 [결과 실행 카드](../normalization-worker/results-and-publication.md)와
[ACK/삭제 카드](../normalization-worker/ack-cleanup-and-lifecycle.md)의 작은 저장 능력을 구체화한다.

## 메서드·입출력

| ID / 능력 | 메서드 후보 | 조건/Receipt |
|---|---|---|
| P10 stage 변경 | BeginStage(binding), AppendItems(binding, batch), StoreBase(binding, base), DiscardStage(binding) | exact descriptor·현재 claim·stage format/version·상태, bounded batch receipt |
| P11 검증/순회 | SealStage(binding), VisitItems(sealed, section, batchSize, visit), CheckReferences(sealed), MarkVerified(checkpoint) | bounded callback 수명·count/digest/evidence 확인·exact stage snapshot의 VerifiedStage |
| P12 발행 | Publish(plan) | PublicationReceipt: Published/Existing·정확 Revision ID/hash·Session/Run/version·ACK identity |
| P13 삭제 stale 폐기 | DiscardDeletedResult(plan) | 검증한 descriptor·authoritative deletion proof·현재 claim·Run/Dispatch obsolete+outbox+audit |
| P14 ACK 제어 | ClaimAck(request), CompleteAck(receipt), RetryAck(plan), FailAck(plan) | 독립 ACK claim/CAS·동일 full binding·현재 nonce/expiry·ACK counter/deadline |

Binding은 Run/job/payload·최종 attempt·source generation·input/VersionSet/result pair·transport hash/size/policy/expiry·
claim nonce·stage format/checkpoint version 등 해당 메서드에 필요한 값이다. 이 표가 거대한 공통 struct를 모든 Port에 주입하라는 뜻은 아니다.
실제 같은 signature/오류 의미면 직접 주입하고, 기술/DTO 변환이 있을 때만 adapter를 만든다.
P10/P11을 무검증 `SaveStage(runID,json)`·`MarkValidated(runID)`로 공개하지 않는다.

## P10/P11 — Stage fencing과 순회 수명

원 bytes의 전체 길이/hash가 맞기 전에는 P10을 호출하지 않는다. stage header와 item은 private이며 일반 Reader에서 접근할 수 없다.
각 mutation은 같은 실제 Tx에서 current Dispatch lease row·Run/attempt/stage binding을 확인한다. 검사 Tx와 저장 Tx를 분리하면
그 사이 재선점이 가능하므로 typed claim이나 checkpoint를 가지고 있다는 이유만으로 CAS를 생략하지 않는다.
append는 `(run_id, section_type, item_identity)`의 중복을 exact content hash/semantic 값과 비교하고 다른 내용은 IdentityConflict다.
UPDATE 가능한 sort-key 보정과 payload 변경을 구분한다. `ON CONFLICT DO NOTHING`을 내용 동일성 증거로 사용하지 않는다.

```go
// 설명용 모듈 internal consumer fragment. 정의/import 생략, 실제 compile/SQL 검증이 아니다.
type StageVisitor interface {
    VisitItems(context.Context, SealedStage, Section, int, func(StagedItem) error) error
}
```

callback은 DB cursor/row buffer의 수명 안에서 동기 실행한다. callback 오류·ctx 취소를 즉시 전파하고 rows를 Close한다.
byte/slice/map을 callback 뒤 보관해야 한다면 명시 복사한다. callback에서 별도 DB writer/Runner·goroutine을 시작하지 않는다.
여러 section/batch statement는 READ COMMITTED에서 자동으로 같은 snapshot이 아니다. **우선 후보**는 lease-fenced RECEIVING 동안
수신을 끝낸 뒤 **SealStage → 고정 내용 순회/참조·digest 검증 → MarkVerified**로 진행하는 immutable checkpoint다.
SealStage는 현재 claim·exact descriptor/내용 incarnation을 결속한 짧은 Tx에서 append/base 변경을 닫는다.
이후 reader는 그 sealed 내용을 읽고 MarkVerified는 같은 incarnation/digest·현재 claim으로 CAS한다.
claim 재선점이 내용 변경 권한을 자동 부활시키지 않으며 rebuild는 별도 현재 binding/새 incarnation으로 명시한다. 같은 proof를 발행까지 결속한다.
source V5에는 이 sealing/version 보장을 그대로 표현하는 schema가 없다. VALIDATED flag만으로 완성됐다고 하지 않고
실제 header/state/version 표현·제약/migration·기존 RECEIVING/VALIDATED 인계는 별도 물리 설계로 검증한다.
mutable 순회+장기 snapshot 대안은 비용/정합성 비교 대상이며 우선안과 임의 혼용하지 않는다.

UTF-16 identity 순서·V1/V2 section/count/hash·Evidence와 supplement 관계를 독립 검증한다.
VisitedItems 개수·정본 digest·descriptor·현재 version이 함께 맞아야 VerifiedStage다. counts만 맞는 부분 stage는 불충분하다.
MarkVerified와 최종 Publish 사이에 다른 attempt/row 변경이 일어나면 proof를 거절한다. 완전한 local stage의 외부 payload expiry 후
재사용은 exact binding/내용 재검증과 현재 data/raw Guard를 모두 만족해야 하며 expiry를 연장하지 않는다.

## P12 — Publish 원자 단위와 Receipt

Publish(plan)은 parent/Session·Artifact·Run/Dispatch·stage를 합의된 순서로 잠근 뒤 fresh clock·현재 Guard/head·
version/token/job/input/result pair·raw/lease·검증 proof를 대조한다. 원자 단위는 다음과 같다.

```text
Revision/manifest/record/evidence/membership/unit/allocation/V2 supplement
 + Session ACCEPTED/createdRevision/raw terminal anchor
 + Run/Attempt/Dispatch terminal + Book latest pointer/revision number
 + disposition/ACK full binding + audit
```

새 저장은 Published, 기존 exact 성공은 Existing receipt로 반환한다. Existing은 이미 저장한 pointer/provenance·result pair/hash·
full ACK binding까지 확인한다. source [Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)의 기존 ACCEPTED 분기를 함께 대조한다.
같은 logical identity의 다른 hash는 오류이며 최신 Revision으로 덮어쓰지 않는다. Book MAX+1은 Book lock/unique·overflow와 함께 검증한다.
Session/Book/Artifact/Run의 expected version 저장 중 하나라도 실패하면 error·전체 rollback이다. commit UNKNOWN에서는 receipt만으로
공개 완료를 단정하지 않고 원 logical key/fence·기존 Revision/Session/outbox로 복구한다.
복합 R2/A2는 Workflow의 최종 같은 Tx에서 공개한다. 일반 Publish를 먼저 호출하는 실행 계획은 허용하지 않는다.
bounded Go heap과 DB INSERT SELECT/집계·lock 비용은 별도다. immutable stage visibility 대안의 schema/FK/read filter는 후속 물리 설계다.

## P13 — 삭제 Proof와 Generation

삭제 proof는 scope kind/ID·request identity·원 source generation·현재 해당 scope generation·blocking 상태를 구분한다.
서로 독립적인 Account/Book/Session generation의 `GREATEST`를 계산했다고 특정 raw source generation 증가가 증명되는 것은 아니다.
Core DiscardStale SQL은 이 집계를 사용하므로 실제 삭제 writer의 세대 전파 규칙을 함께 확인해야 한다. 이 조각만으로 전역 위반/안전을 단정하지 않는다.
Go 후보는 **scope가 결속된 authority proof**를 요구한다. normalization stale ACK의 currentDeletionGeneration 조건에 어떻게
매핑되는지 Context 정본과 writer 전체에서 확인하며, 새 wire field·raw generation column을 독자 추가하지 않는다.

검증 descriptor·정당한 삭제 조건·현재 claim을 만족할 때만 Run/Dispatch/Attempt 폐기·ACK·audit·stage 정리를 같은 Tx로 기록한다.
old attempt·hash failure·지연된 raw TTL 관측을 곧바로 DISCARDED_STALE로 ACK하지 않는다. raw-only 뒤 기존 Revision/Analysis는 보존한다.

## P14 — ACK 재전송

claim은 found bool만 반환할 수 있고 완료/재예약은 현재 nonce/expiry·상태와 exact key/binding의 CAS receipt/error다.
재전송의 ackId/key·job/payload/attempt·payload/result hash·source/current generation·disposition·장기 result 참조는 동일하다.
외부 전송 성공 뒤 CAS 전 crash는 같은 ACK 재전송으로 수렴한다. ACK 오류/expiry는 publication 반복으로 복구하지 않는다.
outbox 삭제/cleanup은 필요한 제어·runtime 부재 checkpoint를 잃지 않도록 lifecycle과 연결한다. 정상 데이터 Guard와 제어 권한을 혼동하지 않는다.

근거: [ResultStore port](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/port/src/main/kotlin/com/refinvest/core/tradingreview/port/outbound/persistence/normalization/TradingNormalizationResultStore.kt)·[Stage/ACK SQL](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·[Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[ACK rows](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAcknowledgementRows.kt)·
[V5](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V5__trading_normalization_publication.sql)·[V7](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V7__trading_result_stage_order.sql)·[V8](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V8__trading_analytics_input_supplement.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)·[Runtime 삭제 정본](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_RUNTIME_DELETION.md).
