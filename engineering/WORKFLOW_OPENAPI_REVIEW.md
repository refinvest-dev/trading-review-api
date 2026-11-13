# Workflow OpenAPI 후보 검토 기록

상태: 구현 전 문서 검토. Context [PR](https://github.com/refinvest-dev/context/pull/66)의 `dfbd950d5f3f5dedf88e3780feca35e08ed57665`를
[Go 경계](../docs/design/workflow-openapi-review.md)에 고정 연결했다. ADR-079/WP01~04는 미채택이다.

## 기준과 선행 상태

| 저장소 | 작업 시작 HEAD |
|---|---|
| Context | `78984805c262b28df098e8d79b496cb9f6fcd1ae` |
| Go | `8faddd713452b0d725e453ce6114a40c67e459d1` |
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |
| Core | `90e4ca8bef9ff18733af5d44db41b5153e46e466` |
| Compute | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| Web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |

[Core #131](https://github.com/refinvest-dev/core-api/pull/131)와
[Integration #61](https://github.com/refinvest-dev/integration/pull/61)은 병합됐다.
#61의 정확 PR head에서 기본 contract sync/API smoke와 고정 SHA 후보 sync 성공을 API로 확인했다.
이는 신규 Reprocessing 업무 수용이나 merge/main 배포 성공 증거가 아니다.
Context 새 spec 전에 exact mapping/gate를 준비하는 순서를 지켰다. 이번 agent는 merge를 수행하지 않는다.

## 검토 결과

| 항목 | 판단 |
|---|---|
| Registry/권위 | 삭제 재정의 없이 재처리 4+4. 별도 audience/scope·service AND 위임·현재 owner/Guard 유지 |
| Request | 8개 outputs/type·required component/config·publish/retry/null·원 namespace/full binding을 schema와 연결 |
| Receipt | 확정 source 410/business 422와 일반 오류/UNKNOWN 분리. 기록해야 할 rejection을 rollback error로 반환하지 않음 |
| Projection | 현재 Run과 최종 공개 child를 분리. Analysis-only target/source·private 비노출·unknown 보정 금지 |
| NULL/VO | 객체/NULL 분기와 enum 제약을 정적 검사. 참조 VO·생성 client/decoder의 실제 호환성은 별도 |
| 계층 | HTTP DTO↔C/Q/Result↔Domain/View/row 분리. 작은 소비자 능력·Tx-bound 포트·현재 WFP 원자 경계를 유지 |

제품 DRAFT는 Context에 두고 Go에서 경쟁 schema/enum·새 module/port를 선제 생성하지 않았다.
이미 작성한 Domain/Use Case·SQL 후보를 실제 구현으로 오인하거나 새 정책을 채택하지 않았다.

## 실제 검사

Context standalone 정적 검사: 8개 operation, 공유 예제 검증 152회, schema 사례 177개, 거절 변이 24개 통과.
기존 Markdown 회귀 3개·Analytics 계약 검사(local links 321 resolved)도 통과했다.
Context 변경 Markdown 8개·상대 링크91개·anchor1개·고정 source17개와 사용자/환경 파일20개 보존을 확인했다.
Go 변경 Markdown 10개·상대 링크356개·anchor7개·고정 source13개, 전체 Markdown189개·상대 링크1201개를 확인했다.
공백/허용 범위·보호 파일 검사를 통과했고 정확 수치는 로컬 `reprocessing-openapi-verification-*.json`에 기록한다.
문서 검사와 기존 Go 기술 CI 결과를 semantic 수용으로 확대하지 않는다.

Context candidate commit의 read-only impact plan은 Core에 9개 변경(add3/update6/delete0)을 제시했고 snapshot apply는 하지 않았다.
정확 Context PR head에서 contract2개·impact preview 성공, dispatch skipped를 API로 확인했다. Go PR head CI는 별도 확인/기록한다.
new Core snapshot/merge 이후 전체 sync·smoke를 이번 로컬 문서 검사로 대신하지 않는다.
로컬 helper/JSON은 integration의 ignored 작업 기록이며 제품 정본/Go 설계의 복제 관리 체계로 커밋하지 않는다.

## 미실행과 후속

WR-DRAFT-01~14 semantic assertion·client generation/decoder/legacy round-trip·실제 service/JWT/authority/CSRF/trace relay·
Member/commit 선형화·SQL/DDL/EXPLAIN/경합/UNKNOWN·private R2/A2/child/Finding 지원·ACK/수명·Analytics actual absence·
Worker/부하·DB/ID/단일 writer/backup restore·신규 업무 E2E는 미실행이다. 새 운영 설정/환경·migration 변경은 없다.

Context merge 후 자동 Core snapshot PR에서 public/internal 두 spec·relative refs·최신 docs/marker를 확인한다.
integration sync가 선행하며 Web 포함 E2E는 `-IncludeWeb`이다. Go snapshot/CONTEXT_REVISION 체계 도입을 주장하지 않는다.
다음 범위는 consumer/legacy·receipt/profile 채택 조건과 남은 gate의 통합 리뷰다. 명시한 첫 업무 범위와 수용을 확정하기 전 구현을 시작하지 않는다.
