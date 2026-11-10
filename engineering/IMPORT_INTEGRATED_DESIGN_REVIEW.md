# Import 설계 통합 리뷰 기록

상태: **문서·source 정합성 리뷰**. 2026-11-11 기준 설계 검토이며 실제 Go 업무/SQL·운영 데이터 감사가 아니다.
Go `dd3cf9867597e644256d0cd37e4f4bfdca03775b`, Context `7c7d6fbee0334e599bd72189a2f65c492e4064f3`, Core `d49a1d84b57d0fdb6d6c73cf48cf7057c0187ef1`, Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`를 고정했다.
[통합 판정표](../docs/design/importing-decisions.md)가 후속 작업 진입점이다. 원제품 정책의 정본은 Context다.

## 리뷰 범위와 결과

Domain 10개 IMP 리뷰·20개 계획, Use Case 12개 IUC 리뷰·24개 계획, Context IC-P01~P06·내부 HTTP draft,
저장 10개 IST 리뷰·24개 계획, Worker 10개 NWR 리뷰·28개 계획, Port/SQL 8개 IPC 리뷰·16개 계획을 대조했다.
이 숫자는 문서에 기록된 범위이며 모든 계획의 실행·도메인 완성도 비율을 뜻하지 않는다.
기존 계획 ID를 유지하며 이번 리뷰에서 동일한 semantic 테스트 목록을 새 namespace로 복제하지 않는다.

| 리뷰 ID | 확인한 점 | 판정/조치 | 관련 기존 검증 계획 |
|---|---|---|---|
| IIR-R01 | Account/Book scope→key와 Import key→scope의 우선안 차이 | 문서 불일치 수정. public request fence→공통 carrier→parent의 한 후보로 통일 | IPC-A03/A14, IUC-R09, Account/Book T01 |
| IIR-R02 | Import 구체 lock 표에서 Root-independent control carrier 생략 | cross-module control 경계 누락 보완. Root 이후 mutation도 같은 anchor·현재 control 검증 | T02-C01~C05, T03-O01~O05, IPC-A13/A14 |
| IIR-R03 | sealing 우선안과 source VALIDATED flag의 보장 범위 차이 | seal-before-verify·내용 incarnation 불변 유지, schema/legacy proof는 미검증 | IPC-A10/A11, NWR-A19/A20 |
| IIR-R04 | DB commit·remote create·grant update가 모두 UNKNOWN 명칭 사용 | 권위·원 identity·영속 복구 자료를 별개로 판정. 자동 generic retry 금지 | IPC-A09/A12, NWR-A05/A10/A22 |
| IIR-R05 | scope proof와 scalar ACK·raw-only 보존의 관계 | 기존 wire 변경 없이 projection 증적 대기. 숫자 집계만으로 safe discard 완료 판정 금지 | IPC-A13, IST-A21~A23, NWR-A07/A25 |
| IIR-R06 | 내부 draft/정적 성공과 실제 public/Core/authority 지원은 다름 | IC 후보 미채택·read-only authority 확장·쓰기 선형화·제품 소비자 수용을 분리 | 기존 Context HTTP/제품 계획, IUC/NWR 계획 |
| IIR-R07 | fence와 semantic Claim 혼용·%w 원인 보존 문구의 경계 불명확 | fence 선점은 판정을 노출하지 않음·현재 Guard 뒤 CompareClaim, raw driver를 Port/public chain에 붙이지 않음 | 기존 P03 오류/replay 계획, IPC-A03, 24번 오류 규약 |

IIR-R01/R02/R07은 **문서 불일치/생략·경계 명확화**를 수정한 결과다. 기존 SQL의 deadlock/정보 유출·삭제 오류를 재현했다는 뜻이 아니다.
나머지는 기존 주의사항을 통합해 과도한 완료 판정을 막는 항목이다. 전체 아키텍처가 runtime 검증을 끝냈다고 하지 않는다.

## 공통 잠금 우선안의 적용 범위

Account/Book T01·transactions·control/count, Import 저장/Port 표에 동일한 상대 순서를 반영한다.
public key가 있는 mutation만 같은 Tx에서 namespace fence를 먼저 잡고, key 없는 Worker는 carrier부터 진입한다.
신규 Account/carrier의 원자 초기화·read-only committed replay·queue-only claim·Artifact-only finish·DBA pause/drain 예외를 구분한다.
carrier의 물리 표현/수명은 기존 T02 증적 대기이며 carrier 없이 Root 삭제 뒤 mutation이 안전하다고 하지 않는다.
실제 권한 검증은 namespace row 존재/보유와 무관하고, 원격 authority 호출은 DB Tx 밖이다.

scope-first 표본 실험과 Core source의 잠금 순서는 해당 SHA의 사실로 유지한다. 공통 namespace-first 우선안을
채택/구현/검증했다고 과거 증적을 다시 해석하지 않는다. 각 SQL의 FK/unique·control overlap·공유 자원까지 포함한 graph가 필요하다.

## 계층·수명·공개 계약의 통합 판정

- Session 소속 Run의 독립 상태·bounded Restore·현재 head와 small capability/CAS는 양립한다. Run table 분리만으로 새 Aggregate/Workflow engine이 되지 않는다.
- inbound req/res와 C/Q/Result·Domain/Reader·Store·Compute wire를 분리한다. 모든 Use Case interface·BaseAggregate/Repository를 강제하지 않는다.
- 일반 Update가 Admission/Publication·terminal clock/삭제를 우회하지 않고, 결과/disposition/ACK는 같은 실제 DB Tx로 확정한다.
- Tx receipt는 provisional, query response 실패/browser abort는 durable 접수 취소가 아니다. Request ctx/stream/JWT는 Worker에 저장하지 않는다.
- exact input/VersionSet/result pair·UTF-16/JCS oracle·기존 ID/hash/key·source generation·legacy NULL을 current/default로 바꾸지 않는다.
- Raw-only와 data lifecycle·정상 data 조회와 control replay·Compute cancel과 실제 자원 부재·R2/A2 staging과 최종 공개를 구분한다.
- lease/attempt/HTTP timeout·grant cutoff·retry elapsed·payload/raw expiry·shutdown drain은 각각의 시계다. 새 hard deadline을 문서 리뷰로 채택하지 않는다.

## 증적과 적용 한계

선행 [Go #41](https://github.com/refinvest-dev/trading-review-api/pull/41)의 merge/main CI를 확인했다.
Context/Core/Compute/Web/integration의 실제 SHA가 [기존 main 재검증](IMPORT_CONTRACT_PROPAGATION_REVIEW.md#main-반영-후-재검증-완료)과
동일하면 해당 clean artifact의 sync/smoke 증거를 재사용하고 새 실행이라고 하지 않는다.
이번 변경은 Go 문서/agent 탐색 경로이며 Context OpenAPI/fixture·Core/Compute business code·DB/environment를 변경하지 않는다.
검사는 Markdown/link·고정 source·불일치 수정·기존 정적 계약 및 Go PR CI 범위로 보고한다.

실제 SQL/EXPLAIN·새 carrier/Stage schema·grant/삭제 경합·UNKNOWN fault injection·authority/profile·운영 ID/DB 인계·
신규 Go 업무 E2E는 미실행이다. 이 리뷰는 제품 초안 채택·Store/HTTP/Worker 업무 구현 전환을 승인하는 기록이 아니다.

후속 [Ledger Domain/모듈 계약](../docs/design/ledger-domain/README.md)에 해당 경계를 작성했다.
10개 source 리뷰·LGR-A01~16은 미실행이며 이번 통합 리뷰의 성공 증거로 승계하지 않는다.
다음은 Ledger 조회/발행 Use Case·C/Q/Result·API req/res 매핑과 source/정본 차이 검토다.
