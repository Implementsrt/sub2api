package upstreampricing

var errPriceCatalogUnavailable = safeError("站点未公布所选计费分组的模型价格，可选择模型价格来源分组")

func (r *Remote) officialCatalog(c Config, group Group) (Catalog, error) {
	if r.OfficialPrices == nil || c.ModelPriceGroupID != "" {
		return Catalog{}, errPriceCatalogUnavailable
	}
	cat := Catalog{Group: group, Models: r.OfficialPrices(), PricingSource: "builtin", RemoteVersion: "sub2api-builtin-reference"}
	if len(cat.Models) == 0 {
		return Catalog{}, safeError("本机参考价格目录尚未就绪，请稍后重试")
	}
	if group.peakRateEnabled {
		return Catalog{}, safeError("此分组有峰谷倍率，请手动核对上游定价")
	}
	if err := finalize(&cat, c.Overrides); err != nil {
		return Catalog{}, err
	}
	return cat, nil
}
