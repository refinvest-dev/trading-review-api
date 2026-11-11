# Analysis Use Case source 차이·미실행 계획

상태: [Use Case 카드](README.md). 기존 AND-A/LUC-A·canonical TR-ACC를 유지하고 아래는 추가 설계 검증 계획이다.

## source 리뷰와 판단

| ID | 관측 | 판단·후속 |
|---|---|---|
| AUC-R01 | Context public Analysis operation은 POST 1·GET 7, cancel/Finding 단독 endpoint 없음 | 8개 public+2개 내부 발행 카드. 내부 단계를 새 endpoint/공통 interface로 선제 생성하지 않음 |
| AUC-R02 | Core builder.prepare는 @Transactional 안에서 대형 read·두 Storage put·UUID 검사 | durable PENDING 접수 뒤 Worker preparation/once-only binding으로 Go 초안 보완. 외부 IO는 Tx 밖 |
| AUC-R03 | V2 eligibility·lossless 두 입력·grant 분리, Compute create 전 full input pin 필요 | V2 proof는 Run/artifact/dispatch 전·전체 artifact binding은 create 전. zero-unit/미준비/손상 구분 |
| AUC-R04 | public key·logical hash·input hash 포함 필드와 VersionSet 표기·publishAsLatest 차이 | AP01 exact namespace/source/원 default pin·intent/terminal 재접수 정합화, 새 hash/다른 source Run 재사용 금지 |
| AUC-R05 | Review required 전역 count vs 세 Metric의 다른 모집단/분모, full quality·createdAt | AP02 versioned per-Metric count 권위·완전 quality·영속 publication 시각 후보, sum/0/현재 clock 금지 |
| AUC-R06 | public generic Metric/resultHash·내부 typed Metric/metricHash·큰 값/근거 arrays | AP03 versioned typed mapper·hash 명명/legacy 수용. 일부 scalar만 임의 노출하지 않음 |
| AUC-R07 | optional metric/role·default unit set 미정, summary first page/reference 의미 부족 | AP04 result-bound set/dedup/order·reference 수명/해석·role-only 의미, Record batch 후 filter 금지 |
| AUC-R08 | evidence metric selector/원 allocationId 없음·flat chain·internal/public role 차이 | LP05/AP04 같은 문맥/bundle/팬아웃·hash/consumer 검토. 임의 SUPPORTING/합성 key 금지 |
| AUC-R09 | public Run 4상태·Compute CANCELLED·attempt retry, 현재 취소 route 없음 | AP05 slice 유지·내부 차단/정리, public 상태/코드/새 route는 별도 Context |
| AUC-R10 | Get/List Run full union·GET responses/410 차이·단일 page snapshot vs cross-page | AP06 issuer/profile/error·safe mapping·정렬/checked offset·bounded serializer·retained result 수명 |
| AUC-R11 | 일반 발행과 private R2/A2·current Guard·sealed result/ACK/expiry·UNKNOWN 다름 | AUC09 Tx owner/AUC10 참여자·same actual Tx·원 receipt·prepare≠ACK·모듈 outbox |
| AUC-R12 | Core #129 미병합·Context/Go source 기준과 기존 main 증적 SHA 차이 | 최신 sync/E2E 수용 승계 금지. schema/업무/운영 인계·후속 Context 채택 별도 |

고정 근거:

- [현재 public schema](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/openapi/core-api.yaml), [API](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REVIEW_API.md),
  [Persistence](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_REVIEW_PERSISTENCE.md), [Lifecycle](https://github.com/refinvest-dev/context/blob/f00d277681d18f03ce59e2013fc5bbe877ae3c30/docs/TRADING_DATA_LIFECYCLE.md).
- [Core input builder](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/TradingAnalyticsInputBuilder.kt),
  [Revision Reader](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/JdbcTradingAnalyticsRevisionReader.kt),
  [Artifact store](https://github.com/refinvest-dev/core-api/blob/d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1/tradingreview/adapter/storage/src/main/kotlin/com/refinvest/core/tradingreview/adapter/storage/LocalTradingAnalyticsArtifactStore.kt).
- [Compute job orchestration](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_jobs.py),
  [input validation](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_input.py),
  [typed result projection](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/analytics_result.py),
  [identity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/analytics/identity.py),
  [integrity](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/analytics/result_integrity.py),
  [job persistence](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/persistence/postgres/trading_analytics_jobs.py).

Core tracked TR과 Web src에서 현재 Analysis operation/경로를 재검색했으며 직접 대응 구현/호출은 찾지 못했다.
직접 이름/경로 미발견은 동적 route/generated client·실제 배포/사용자 DB·외부 consumer 부재 증명이 아니다.

## 새 미실행 수용 계획

AUC-A01~22는 **미실행**이며 새 업무 테스트/fixture를 만들거나 성공한 것이 아니다. 기존 AND/LUC와 겹치는 것은 동일 증적에 연결한다.

| ID | 조건/실행 | 기대 결과 |
|---|---|---|
| AUC-A01 | service/delegation/현재 authority·foreign/삭제/staging/legacy V1·V2 zero-unit | approved 경계·exact proof·불가 시 Run/artifact/dispatch 전 거절, 임의 profile/0 합성 없음 |
| AUC-A02 | optional/null/current 교체·publishAsLatest omitted/true/false·same key | 원 resolved pin·semantic replay/conflict, 오늘 current/의도 덮기 없음 |
| AUC-A03 | 다른 key/같은 logical hash·다른 Revision/artifact/publish intent·terminal FAILED | 채택한 AP01 source/intent/새 접수 정책·원 Run 불변, 자동 재라벨/재실행 없음 |
| AUC-A04 | admission 각 DML 실패·삭제 경합·commit/응답 UNKNOWN·browser abort | Run/Dispatch/멱등 전체 원자성·원 receipt 복구·현재 조회, durable 작업 자동 취소 없음 |
| AUC-A05 | 대형 source와 느린 Storage·HTTP disconnect·prepare lease 재선점 | 짧은 admission 후 독립 Worker·원 checkpoint·bounded read/IO, request timeout과 작업 수명 분리 |
| AUC-A06 | 두 artifact 중 하나 준비/등록 실패·공유 채택·bind commit UNKNOWN | 두 input once-only 원자 binding·권위 adoption/cleanup·다른 Run artifact 보존 |
| AUC-A07 | preparation pending/failed/bound snapshot·RUNNING인데 binding 없음·다른 input 재bind | 상태별 valid shape/Restore·complete create 전 조건, zero/default hash 보정 없음 |
| AUC-A08 | Compute 503/동일 create replay·grant update UNKNOWN·actual expiry | 원 key/body/binding·approved backoff·HTTP 미접수로 되돌림/새 key 없음 |
| AUC-A09 | public status poll 중 Worker 진전·retryable attempt/Cancel·저장 손상 | 로컬 snapshot·4상태/필수 fields·AP05 mapping, GET의 외부 쓰기/거짓 404 없음 |
| AUC-A10 | Run list 빈/초과/overflow·새 Run/삭제와 count·large full union | parent/items/total 일관·checked offset/승인 순서, cross-page 보장 과장/summary 교체 없음 |
| AUC-A11 | Review nonterminal/FAILED·published retained result·Compute TTL/ACK expiry | 완료한 Go 결과만 current lifecycle로 조회, 재계산/Compute TTL 410 없음 |
| AUC-A12 | 서로 다른 Metric 모집단·전역 counts·quality base·createdAt/lineage unknown | AP02 승인 projection·완전 근거·sum/0/[]/clock 합성 없음 |
| AUC-A13 | 3 typed Metric·AVAILABLE zero/nullable·currency/distribution/pairs·hash 종류 | AP03 lossless mapping/primary·정확 단위·원 hash 의미, 필드 조용한 축소 없음 |
| AUC-A14 | summary first page·reference/role/reason·같은 unit 여러 metric | AP04 approved 문맥/total/order·접근 검증, 임의 token/default role 없음 |
| AUC-A15 | metric/role omitted/role-only·classification 없는 source unit·membership 중복 | 승인 set/dedup/outcome/오류·unit total, 0 outcome/후처리 filter 없음 |
| AUC-A16 | Record exact unit batch 누락/다른 Revision·같은 UnitID·concurrent delete | 원 page 순서·complete 대응/current Guard, skip/다른 latest 대체 없음 |
| AUC-A17 | evidence 다수 record·direct refs·큰 allocation fan-out/선택자 부재·raw-only | AP04/LP05 완전 chain/approved masking·원 identity/hash·raw 미복원 |
| AUC-A18 | 각 operation invalid ID/page/권위/DB·미선언 failure·trace | AP06 정확 safe envelope/status·민감 원인 차단, dependency를 404/empty로 숨김 없음 |
| AUC-A19 | stream cap/중단·descriptor/section/hash/closure mismatch·seal 후 변경 | bounded verify·fixed incarnation·승인 실패/cleanup·partial 공개/PERSISTED 없음 |
| AUC-A20 | 일반 발행 각 DML/CAS·Book pointer/ACK 실패·commit UNKNOWN·stale attempt | same Tx rollback/원 binding Existing·권위 receipt 복구·늦은 공개 없음 |
| AUC-A21 | ACK 실패/성공 직후 crash·404 전후 expiry/409·삭제/취소 progress | 동일 ACK/정확 stale cause·incident/expiry 종료·재발행/취소 접수만으로 purge 완료 없음 |
| AUC-A22 | private R2 read/input 준비·A2 실패·최종 Tx 실패/UNKNOWN·TTL | prepared capability·R1/A1 유지·R2/A2 단일 공개/복구·prepare≠ACK; LUC-A16/17 |

## 다음 단계

[Context ADR-078 연결](../analysis-contract-review.md)에 AP01~06의 의미/대안·consumer/legacy·AR-G01~08·
새 16개 미실행 계획과 채택/전파·복구 순서를 구체화했다. source 검토/정적 CI를 정책/실행 수용으로 승계하지 않는다.
다음은 versioned read·내부 HTTP OpenAPI 초안과 정적 검증 기준이다. Go 내부 입력 준비 보완과 제품/새 schema 채택은 다르다.
이후 Analysis 저장/Tx·Worker 실행/실제 protocol·교차 Workflow 명세로 이어간다.
Core snapshot/실제 DB·ID/checkpoint·부하/장애·명시 구현 전환은 별도 gate다.
