# 결과 수신·Staging·Publication 실행 카드

상태: [Worker 검토안](README.md)의 W05~W07. 실제 새 streaming/SQL·메모리/성능/경합 검증은 미실행이다.
[저장 발행 경계](../importing-storage/artifacts-publication-and-ack.md)와 Context
[Result Delivery](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_NORMALIZATION_RESULT_DELIVERY.md)·[Integrity](https://github.com/refinvest-dev/context/blob/7c7d6fbee0334e599bd72189a2f65c492e4064f3/docs/TRADING_NORMALIZATION_RESULT_INTEGRITY.md)를 따른다.

## W05 — Descriptor와 Exact Bytes

1. RESULT_READY claim을 commit하고 현재 scope/head/lease와 Run/job/최종 attempt·source generation·input/version/result pair를 확인한다.
   `COMPLETED` status만으로 publication을 승인하지 않는다.
2. descriptor의 exact identity·required counts/digests·media/encoding·정책·payload ID·길이/hash/expiry를 검증한다.
   locator는 opaque ID의 고정 인증 endpoint다. 반환 URL을 임의 host로 따라가거나 public Signed URL을 만들지 않는다.
3. 원 응답 entity bytes를 보호된 spool에 작은 buffer로 기록하며 incremental SHA-256·실제 byte count를 계산한다.
   transparent decompression·BOM·재인코딩·JSON 재직렬화를 허용하지 않는다.
4. Content-Length가 있으면 사전 상한/descriptor와 대조하고 actual count를 끝까지 검사한다. 없어도 streamed 상한을 강제한다.
   실제/선언 길이 초과는 즉시 취소·정리, EOF 뒤 길이/hash 일치를 확인한다.
5. **전체 transport hash가 맞은 뒤** spool을 재열어 parser·staging을 시작한다. hash 전 JSON/domain 처리나 DB stage 쓰기 금지다.
6. 모든 return/error·취소 경로에서 reader/response·spool을 Close하고 정리한다. 정리 실패는 영속 cleanup으로 남기며 확정 publication을 되돌리지 않는다.

V1은 SINGLE_RESOURCE 전체 재조회다. range/resume/page/chunk는 새로 도입하지 않는다.
네트워크 중단은 STREAM_ABORTED, exact 길이 불일치와 hash 불일치는 별도다. 정본 transport hash mismatch는
같은 payloadId를 **한 번만** 전체 재조회하며, 이 allowance가 다음 claim/재기동에서 무한 재생성되지 않도록 durable 상태/복구 규칙을 정한다.
Core [Processor](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingNormalizationResultProcessor.kt)는 한 `processOne` 내부에서 두 번 download한다. 같은 호출 안 allowance와 영속 재시도 이력은 별도로 검증한다.

정상 계약 범위 payload에 대한 disk quota/처리 timeout 부족은 payload 초과로 위장하지 않는다.
Run이 pin한 delivery maximum·descriptor/actual bytes, local parser depth/token/item/batch 한도와 host spool/동시성 quota를 각각 구분한다.
Core/Compute 관측 50/512MiB는 운영값이며 영구 계약 상수가 아니다. 최대 upload 50MiB와 result maximum도 다른 한도다.

## W06 — Bounded Stage와 독립 검증

| 단계 | 영속/수명 계약 |
|---|---|
| 시작 | exact descriptor/attempt/input/result pair와 stage format·lease를 결속, 기존 다른 stage를 묵시 재사용하지 않음 |
| parse | duplicate JSON key·identity·잘못된 숫자/시간·필수/NULL·섹션/참조 검증. 금액/큰 ID를 float64로 축약하지 않음 |
| item batch | 현재 lease 검증과 stage 변경을 같은 Tx에 둠. bounded slice를 저장 후 비우고 도메인/driver alias를 장기 보관하지 않음 |
| digest | stable identity 순으로 bounded iteration. UTF-16/JCS 정본을 Go rune/byte/DB locale 순서로 대체하지 않음 |
| 참조 | canonical record/evidence·ReviewUnit/allocation·Manifest/count 및 해당 V2 supplement 1:1 검증 |
| 완료 checkpoint | 정확 descriptor/item-set·counts/digests·format·attempt/version과 검증 완료를 결속. 후속 변경이 검사 결과를 무효화함 |

Singleton manifest/quality의 중첩 배열도 bounded item으로 처리한다. 전체 JSON tree·모든 stage item·모든 근거를 heap에 만들지 않는다.
Go decoder를 쓴다는 사실만으로 duplicate key/깊이/token/정밀도 제한이 충족되지 않는다. parser 선택과 제한은 후속 구현 검증 대상이다.
Stage row가 몇 개 있거나 declared count만 같다고 수신 완료가 아니다. 다른 row 값·다른 descriptor/hash는 conflict다.

crash 뒤에는 exact binding·지원 stage format·모든 필수 section/count/실제 digest가 확인된 local stage만 독립 재검증 후 재사용한다.
완전하게 보존된 local stage는 외부 payload 만료 뒤에도 검증/발행 후보가 될 수 있으나 fresh 다운로드 권한을 뜻하지 않는다.
현재 scope/raw·Run/head/attempt·lease·발행 조건은 여전히 필요하며 결과 만료가 삭제 차단을 무효화하지 않는다.
불완전/legacy format은 안전하게 다시 수신하거나 정리한다. 이미 만료된 resource에서 누락 데이터를 추정하지 않는다.

lease 상실은 이 Worker의 stage/publish 권한 상실이다. 늦은 Worker가 새 owner의 stage를 지우거나 실패 상태로 덮지 못한다.
long stage가 lease를 넘으면 멈추고 fenced checkpoint로 재개한다. 갱신을 도입할 경우 bounded heartbeat/renew CAS·최대 처리 예산을
먼저 정한다. 이전 Tx scope나 goroutine을 살아 있는 것으로 취급해 권한을 연장하지 않는다.

## W07 — 최종 Publication

외부 계산/다운로드·큰 독립 검증은 끝낸 뒤 parent-first 단일 Tx에서 다음을 다시 대조한다.

```text
current owner/data+raw scope permits publication
  + Session active Run + attempt/job/dispatch + current lease
  + exact immutable input/VersionSet/result pair/source generation
  + verified stage descriptor/checkpoint/items unchanged
       -> Revision/manifest/records/evidence/membership/V2 supplement
       -> Session ACCEPTED/createdRevision + Run/attempt/dispatch completion
       -> Book latest pointer/revision number + disposition/ACK outbox + audit
       -> COMMIT
```

partial DML 뒤 오류는 callback까지 전파해 전체 rollback한다. 같은 logical success/hash의 중복은 기존 publication으로 수렴하고,
같은 identity·다른 hash는 conflict다. CAS 0건을 곧바로 성공/no-op 또는 삭제 stale로 분류하지 않는다.
commit UNKNOWN은 원 logical key·권위 fence·영속 Revision/Session/ACK로 복구하며 결과 재발행·새 revision number 발급을 자동 반복하지 않는다.

Raw expiry를 확인했지만 해당 durable generation/삭제 decision이 아직 없으면 stale generation을 만들어 ACK하지 않는다.
삭제 lifecycle과 현재 claim으로 수렴시킨다. `DISCARDED_STALE`은 삭제 조건에 맞는 검증된 descriptor와 decision이 있을 때만 가능하다.
old attempt·무결성 실패·publication 일시 장애는 이 disposition의 대체 조건이 아니다.

Core의 대형 INSERT SELECT/JSON 집계를 단순 포팅해 짧은 Tx를 보장했다고 하지 않는다. bounded Go heap·DB 비용·lock 시간을
따로 측정하고, row copy와 immutable stage visibility 대안은 [저장 설계](../importing-storage/artifacts-publication-and-ack.md)에서 검토한다.
복합 재처리 R2/A2는 Workflow의 최종 단일 Tx에 참여하며 준비 중 R2만 정상 query에 보이지 않는다.

근거: [Processor](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingNormalizationResultProcessor.kt)·[Streaming parser](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/NormalizationResultStreamingReader.kt)·[Staged verifier](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/NormalizationStagedResultVerifier.kt)·[ResultStore](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingNormalizationResultStore.kt)·
[Publication](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcLedgerRevisionPersistenceAdapter.kt)·[Compute result client](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/compute/src/main/kotlin/com/refinvest/core/tradingreview/adapter/compute/RestClientTradingNormalizationClient.kt)·[Spool](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/compute/src/main/kotlin/com/refinvest/core/tradingreview/adapter/compute/NormalizationResultSpool.kt).
