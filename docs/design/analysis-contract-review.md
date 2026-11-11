# Analysis Context 계약 리뷰 연결

상태: **AP01~06·ADR-078 DRAFT 미채택**. [Context PR](https://github.com/refinvest-dev/context/pull/61)·고정 commit `e8cc766db94063e0b7f72eed678b97e783663c58`를 참조한다.
현재 public/Compute OpenAPI·계산/hash/vector·상태/ACK·업무 코드/DDL은 변경하지 않는다.
초안 merge·정적/기술 CI 성공을 정책 채택·Go Analysis 구현·이관 완료로 해석하지 않는다.

## 정본 후보와 Go 책임

| 문서 | 읽을 내용 |
|---|---|
| [접수·운영](https://github.com/refinvest-dev/context/blob/e8cc766db94063e0b7f72eed678b97e783663c58/docs/TRADING_REVIEW_ANALYSIS_CONTRACT_DRAFT.md) | AP01 원 effective pin/source/publish·실패 재접수, AP05 취소, AP06 ingress/오류/수명 |
| [Review·typed Metric](https://github.com/refinvest-dev/context/blob/e8cc766db94063e0b7f72eed678b97e783663c58/docs/TRADING_REVIEW_ANALYSIS_RESPONSE_DRAFT.md) | AP02 per-Metric count/quality/stamp·AP03 typed wrapper·Metric/Analysis hash |
| [selection·근거](https://github.com/refinvest-dev/context/blob/e8cc766db94063e0b7f72eed678b97e783663c58/docs/TRADING_REVIEW_ANALYSIS_SELECTION_DRAFT.md) | AP04 default/role/reason set·classification absent·7role·summary/reference·allocation/direct page |
| [consumer·수용/전파](https://github.com/refinvest-dev/context/blob/e8cc766db94063e0b7f72eed678b97e783663c58/docs/TRADING_REVIEW_ANALYSIS_CONTRACT_ACCEPTANCE_DRAFT.md) | AR-G01~08·16개 미실행 계획·legacy/source·snapshot/운영 순서 |
| [Go AUC-01~10](analysis-usecases/README.md) | public 8개/내부 발행 2개·C/Q/Result·입력 준비/Tx/Guard·새 22개 미실행 계획 |

Context는 제품 의미·API/version/hash·채택/호환성, Go는 Module First·작은 소비자 Port·Tx-bound capability·
Domain/Reader/Store·once-only preparation과 실제 저장/이관 설계를 소유한다. 새 계약 리뷰를 새 Go 타입/패키지 생성 승인으로 확대하지 않는다.

## 후보별 잔여 조건

| 후보 | Context 우선 권장 | Go/consumer 검증 |
|---|---|---|
| AP01 | same-key 최초 effective pin·full source/publish binding, legacy logical 충돌은 보수적 conflict | exact scope/VersionSet projection·receipt/원 ID·원 request equality·실패 새 접수/유일성·삭제 proof |
| AP02 | versioned Review에서 per-Metric 통계 권위·완전 source quality·Go 영속 publication stamp | 전역 sum/union/0 금지·legacy response/proof·unknown lineage·bounded serializer |
| AP03 | 원 typed Metric을 보존하는 read wrapper·전체 Analysis hash와 metricHash 구분 | typed value/null/단위·원 immutable projection·decoder/cache·hash oracle. Run ID를 source Metric에 추가해 재hash하지 않음 |
| AP04 | result-bound Unit set·classification null vs UNAVAILABLE·7role·독립 direct page | prior/candidate 근거·unit/membership/group total 구분·Record exact batch·LP05 팬아웃/완전 chain |
| AP05 | public 8개 유지·내부 삭제/재처리 취소 fence/정리 우선 | unexpected Compute CANCELLED/접근 가능한 Run terminal mapping 미확정. 임의 enum/failure 정상화 없음 |
| AP06 | 별도 service/위임/operation·현재 authority/Guard·명시 오류/목록/수명 | Core authority/Go commit 선형화·relay/정확 code·current snapshot·HTTP/SQL·부하/운영 |

AP01의 새 실패 Run 재접수·server-selected/명시 tuple 동등성·publish conflict도 미채택 후보다.
legacy logical hash에 새 필드를 몰래 추가하거나 다른 Revision의 Run을 재라벨하지 않는다.
local FAILED는 Compute 종료 증거가 아니다. 새 접수의 기존 dispatch/발행 fence·late payload/정리 책임을 확인하며
현재 attempt/삭제 generation 외의 새 stale ACK 원인을 만들지 않는다.
VersionSet 전체 비교와 등록 hash를 구분하며 자기 hash 필드를 포함한 객체를 임의 재hash해 새 계약을 만들지 않는다.
AP02/03/04는 coherent read version/consumer 전환으로 묶는 방향이며 current required count/4role/flat DTO를 부분 교체하지 않는다.
read view의 version은 Compute 계산/result schema/hash와 별개다. wrapper만으로 Compute V2·재계산/새 Revision이 필요하다고 단정하지 않는다.

## 입력 준비·발행·삭제의 경계

V2 eligibility는 계속 Run/artifact/dispatch 이전이다. durable PENDING/QUEUED 이후 Worker 준비와 create 전 once-only
두 artifact binding은 Go의 우선 설계다. preparation pending/실패의 absent binding과 RUNNING 전 full binding을 구분한다.
입력 준비 retry/lease·실행/cleanup 예산은 미확정이다. Job 생성부터의 Compute 24h cutoff가 준비를 제한한다고 보지 않는다.
새 hard deadline·무기한 staging·custody ACK/TTL을 도입하지 않는다. ADR-071/073·기존 ingress DRAFT도 자동 채택하지 않는다.

일반 발행의 Analysis Tx owner·Workflow R2/A2 최종 Tx 참여자·sealed stage/원 receipt·현재 Record Guard/Book pointer·
모듈별 ACK Outbox commit 후 전송을 유지한다. prepare는 PERSISTED가 아니고 ACK 실패가 결과 재발행을 유발하지 않는다.
브라우저 abort/timeout은 durable 작업 취소가 아니고 취소 접수·TTL은 실제 purge 완료가 아니다.
Raw-only는 Ledger/Analysis를 보존하며 현재 generation과 immutable source pin을 혼용하지 않는다.

## 검증·전파와 다음 단계

Context 링크/source·현재 8개 operation/기존 shape와 원 normalization/Analytics 정적 계약·문서/impact 회귀를 확인했다.
새 16개 제품 계획·Go AUC/AND/LUC·실제 HTTP/JWT/authority·업무 SQL/경합/부하·운영 인계는 미실행이다.
현재 OpenAPI/fixture·사용자 수정/환경 파일을 유지한다. 이전 Import main 증거를 새 Analysis 업무 성공으로 승계하지 않는다.
Core snapshot #129는 조사 시 미병합이며 candidate plan에는 미전파 Ledger/ADR/API도 포함된다.
Context main 이후 snapshot 자동화/최신 PR diff·CI를 다시 확인하고 E2E 전 sync gate를 유지한다.
Go는 고정 Context 링크로 추적하며 snapshot 체계가 이미 구축됐다고 주장하지 않는다.

[후속 HTTP 초안 연결](analysis-http-contract-draft.md)에 operation/req/res·별도 service/위임 profile·오류·정적 검증 한계를 구체화했다.
integration #59로 exact pair 분류/gate를 준비했으며 해당 main 반영 전 Context preview를 우회하지 않는다.
후보 정책/legacy/authority 수용 전 새 view/profile/code를 활성화하지 않는다.
이후 저장/Tx·Worker·Workflow와 실제 DB/ID/checkpoint·단일 writer/복구 검증을 이어간다. 명시 구현 전환은 별도다.
