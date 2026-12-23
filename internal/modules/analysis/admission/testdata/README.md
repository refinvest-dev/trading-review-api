# Analysis 접수 key vector

`analysis-admission-keys-v1.json`은 context `fixtures/trading-analysis-admission/analysis-admission-keys-v1.json`
(commit `c8d2f32`, ADR-102)의 고정 복사본이다. 테스트가 sibling checkout 없이 돌도록 두며 여기서 값을 고치지
않는다. 정본이 바뀌면 context 파일을 다시 복사하고 이 commit을 갱신한다. 값은 승인 catalog나 배포 지원을 뜻하지 않는다.
