package secrets

import "testing"

// The China regions have their own domain.
func TestAWSServicesOfTheChinaRegions(t *testing.T) {
	for region, host := range map[string]string{"us-east-2": "git-codecommit.us-east-2.amazonaws.com", "cn-north-1": "git-codecommit.cn-north-1.amazonaws.com.cn"} {
		store, err := newCodeCommit(region, "", nil, nil)
		if err != nil || store.host != host {
			t.Errorf("%s: %v", region, err)
		}
	}
	registry, err := newECR("cn-northwest-1", "", nil, nil, nil)
	if err != nil || registry.address != "https://api.ecr.cn-northwest-1.amazonaws.com.cn/" {
		t.Errorf("ecr in China: %v", err)
	}
}
