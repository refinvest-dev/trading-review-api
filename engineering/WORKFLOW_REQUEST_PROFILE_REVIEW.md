# ADR-082 채택 전 source·국소 동작 리뷰

작성일:2026-11-16. Go 기준 `410811060d02acffe3d1487aaaaacae2d1a37ad2`, Context 후보 `e02efc6f9d56ae9e9f405f713a6cd42028203adc` / [PR](https://github.com/refinvest-dev/context/pull/77).
[설계 리뷰](../docs/design/workflow-request-profile-review.md)·[격리 SQL 계획](../docs/design/workflow-receipt-storage/sql-verification-plan.md)을 함께 읽는다.

## 핵심 결과

기존 Compute hash는 Config 문자열을 JCS로 hash하고 DTO는 datetime을 다시 출력한다. 같은 instant의 offset/소수초 표기를 곧바로 동일 Config/execution으로 취급할 수 없었다.
Context 후보의 동일 시점 자동 동등화 권고를 수정하고, 새 profile 입력부터 UTC Z·fraction0 생략/비영6자리로 고정하는 방향을 권고했다. ADR-082는 여전히 미채택이다.
구조/무손실/오류 분리는 채택 권고, 정확 크기 수치/int32 upper bound는 근거 확보 전 보류다. 기존 profile/ID/key/hash/receipt·ADR-080/081은 유지한다.

## 실제 확인

Compute `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963`의 기존 analysis_config_hash를 원 고정 fixture와 synthetic 변형으로 직접 호출했다.
원 expected hash 일치, 동일 instant의 offset·zero fraction 변형2종의 hash 불일치, object key 순서 동등,2^31 hash 허용/2^53 canonical 거절을 확인했다.
기존 Compute 가상환경(Pydantic2.13.4)의 model_validate/model_dump6사례에서 zero/짧은 fraction 변형과 canonical 후보 표기 유지를 관측했다. nested extra 거절·2^31 DTO 허용도 확인했다.
별도 환경/설치·source 수정·HTTP/DB/Compute job 실행은 없었다. 이 관측은 DTO/순수 함수 범위이며 전체 admission/Metric 실행 수용이 아니다.
Core builder/canonicalizer·Compute route·Web 오류 source와 정확 fixed path/관측은 Context [리뷰](https://github.com/refinvest-dev/context/blob/e02efc6f9d56ae9e9f405f713a6cd42028203adc/docs/TRADING_REVIEW_REPROCESSING_REQUEST_PROFILE_REVIEW_DRAFT.md)를 따른다.

선행 Context #76/Go #73 병합·여섯 저장소 local/remote main 일치를 재확인했다.
Core snapshot #140은 병합됐고 head `546c9207863628d05f5913bce0f65a2a394820f9`의 기존 CI 성공을 확인했다.
작성 전 Core `54892e23b3fca9d6e624176b17cc57ff40c01776` / Context `30363dd3e41e566f264adc51ce94d7ca0c3871f4`의 문서64개 동기화 검사를 통과했다.
Context Markdown 회귀3개·Analytics 정적 계약/문서 상대 링크411개를 통과했다. YAML/checker 무변경으로 local 전체 No-Run checker는 재실행하지 않았다.
변경 링크/anchor/fixed source·fence/공백·허용 범위·전체 Go 링크·보호 파일20개 hash를 검사하고 PR/로컬 기록에 최종 집계·정확 head CI·read-only 전파 계획을 남긴다.

## 미실행과 다음 경계

새 정책 채택·YAML/hash/vector·production codec/Store/HTTP/Worker·DDL/migration·실제 SQL/잠금/UNKNOWN·부하/키 회전/실제 부재/backup restore·운영 inventory/E2E는 없다.
SQL 검증 계획은 disposable loopback integration schema와 실제 Runner·synthetic relation/능력의 기술 범위만 제안했다. 실험 source/실행은 별도 범위다.
문서/국소 관측/기존 CI는 업무 의미/운영 활성화 증거가 아니다. 다음은 ADR-082 채택/수정/보류 결정과 별도 기술 실험 범위를 확정하는 것이다.
